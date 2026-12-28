package tunnel

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

var trycloudflareRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// ParseCloudflaredURL extracts the tunnel URL from a cloudflared log line.
func ParseCloudflaredURL(line string) (string, bool) {
	match := trycloudflareRe.FindString(line)
	if match == "" {
		return "", false
	}
	return match, true
}

// Tunnel represents an active tunnel process.
type Tunnel struct {
	cmd  *exec.Cmd
	URL  string
	Done chan struct{} // closed when the tunnel process exits
}

// ApprovalRequired keeps the private link separate from the loggable error text.
type ApprovalRequired struct{ URL string }

func (e *ApprovalRequired) Error() string {
	return "Funnel authorization required. Approve access, then retry."
}

// Accept only Tailscale sign-in or admin links from CLI output.
func TailscaleAuthURL(line string) string {
	for _, word := range strings.Fields(line) {
		if !strings.HasPrefix(word, "https://") {
			continue
		}
		u, err := url.Parse(word)
		if err == nil && u.User == nil && (u.Host == "login.tailscale.com" || u.Host == "controlplane.tailscale.com") && u.Path != "" {
			return word
		}
	}
	return ""
}

func cloudflareArgs(port int, protocol string) []string {
	args := []string{"tunnel", "--url", fmt.Sprintf("http://localhost:%d", port)}
	if protocol != "" {
		args = append(args, "--protocol", protocol)
	}
	return args
}

var tsURLRe = regexp.MustCompile(`^https://[a-zA-Z0-9.-]+\.ts\.net/?$`)

func Start(ctx context.Context, provider string, localPort int, protocol string) (*Tunnel, error) {
	var cmd *exec.Cmd
	switch provider {
	case "tailscale":
		cmd = exec.CommandContext(ctx, "tailscale", "funnel", fmt.Sprint(localPort))
	case "cloudflare":
		cmd = exec.CommandContext(ctx, "cloudflared", cloudflareArgs(localPort, protocol)...)
	default:
		return nil, fmt.Errorf("unknown tunnel provider: %q", provider)
	}
	if cmd.Err != nil {
		return nil, fmt.Errorf("%s not found on PATH. Install it and restart VRShare", cmd.Path)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting %s: %w", provider, err)
	}
	t := &Tunnel{cmd: cmd, Done: make(chan struct{})}
	type result struct {
		url string
		err error
	}
	ready := make(chan result, 1)
	var once sync.Once
	publish := func(r result) { once.Do(func() { ready <- r }) }
	var readers sync.WaitGroup
	for _, scanner := range []*bufio.Scanner{bufio.NewScanner(stdout), bufio.NewScanner(stderr)} {
		readers.Go(func() {
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if provider == "tailscale" {
					if link := TailscaleAuthURL(line); link != "" {
						publish(result{err: &ApprovalRequired{URL: link}})
						continue
					}
					if tsURLRe.MatchString(line) {
						publish(result{url: line})
					}
				} else if link, ok := ParseCloudflaredURL(line); ok {
					publish(result{url: link})
				}
				log.Printf("[%s] %s", provider, line)
			}
		})
	}
	go func() {
		readers.Wait()
		err := cmd.Wait()
		if err != nil {
			publish(result{err: fmt.Errorf("%s exited: %w", provider, err)})
		} else {
			publish(result{err: fmt.Errorf("%s exited without providing a public URL", provider)})
		}
		close(t.Done)
	}()
	// Prompting for permission must never leave the dashboard stuck on Starting.
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case r := <-ready:
		if r.err != nil {
			if _, ok := r.err.(*ApprovalRequired); ok {
				t.Stop()
			}
			return nil, r.err
		}
		t.URL = r.url
		return t, nil
	case <-ctx.Done():
		t.Stop()
		return nil, ctx.Err()
	case <-timer.C:
		t.Stop()
		return nil, fmt.Errorf("%s timed out waiting for a public URL", provider)
	}
}

func (t *Tunnel) StreamURL() string {
	return strings.TrimRight(t.URL, "/") + "/stream.m3u8"
}

func (t *Tunnel) MP4URL() string {
	return strings.TrimRight(t.URL, "/") + "/stream.mp4"
}

func (t *Tunnel) Stop() {
	killTree(t.cmd)
	// The reaper goroutine calls cmd.Wait() and closes Done; wait for it so the
	// process is fully reaped (no zombie) and we don't call Wait twice.
	if t.Done != nil {
		<-t.Done
	}
}
