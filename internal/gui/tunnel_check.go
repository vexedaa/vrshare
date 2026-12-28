package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/vexedaa/vrshare/internal/tunnel"
)

type TailscaleProfile struct {
	ID       string `json:"id"`
	Account  string `json:"account"`
	Tailnet  string `json:"tailnet"`
	Selected bool   `json:"selected"`
}

type TunnelProviderStatus struct {
	Name       string             `json:"name"`
	Label      string             `json:"label"`
	Installed  bool               `json:"installed"`
	Authorized bool               `json:"authorized"`
	Ready      bool               `json:"ready"`
	StatusText string             `json:"statusText"`
	Account    string             `json:"account"`
	Profiles   []TailscaleProfile `json:"profiles"`
}

func tailscaleCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "tailscale", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

func listProfiles(ctx context.Context) []TailscaleProfile {
	data, err := tailscaleCommand(ctx, "switch", "--list", "--json").Output()
	var profiles []TailscaleProfile
	if err != nil || json.Unmarshal(data, &profiles) != nil {
		return nil
	}
	return profiles
}

func checkTunnelProviders() []TunnelProviderStatus {
	cf := TunnelProviderStatus{Name: "cloudflare", Label: "Cloudflare Quick Tunnel", StatusText: "Not installed"}
	if _, err := exec.LookPath("cloudflared"); err == nil {
		cf.Installed, cf.Authorized, cf.Ready = true, true, true
		cf.StatusText = "Ready to share"
	}
	ts := TunnelProviderStatus{Name: "tailscale", Label: "Tailscale Funnel", StatusText: "Not installed"}
	if _, err := exec.LookPath("tailscale"); err == nil {
		ts.Installed = true
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		// Signed-out clients can still return structured status with a nonzero exit.
		data, _ := tailscaleCommand(ctx, "status", "--json", "--peers=false").Output()
		ts.readStatus(data)
		ts.Profiles = listProfiles(ctx)
		for _, p := range ts.Profiles {
			if p.Selected && ts.Account == "" && ts.Authorized {
				ts.Account = p.Account
			}
		}
	}
	return []TunnelProviderStatus{cf, ts}
}

func (ts *TunnelProviderStatus) readStatus(data []byte) {
	var status struct {
		BackendState string
		Self         struct {
			UserID       int64
			Online       *bool
			CapMap       map[string]json.RawMessage
			Capabilities []string
		}
		User map[string]struct{ LoginName string }
	}
	if json.Unmarshal(data, &status) != nil {
		ts.StatusText = "Cannot reach Tailscale"
		return
	}
	switch status.BackendState {
	case "NeedsLogin", "NoState":
		ts.StatusText = "Signed out"
		return
	case "NeedsMachineAuth":
		ts.StatusText = "Device approval required"
		return
	case "Running", "Stopped":
	default:
		ts.StatusText = "Tailscale is connecting"
		return
	}
	ts.Account = status.User[strconv.FormatInt(status.Self.UserID, 10)].LoginName
	ts.Authorized = true
	if status.BackendState == "Stopped" || (status.Self.Online != nil && !*status.Self.Online) {
		ts.StatusText = "Disconnected"
		return
	}
	// Account login and permission to publish on HTTPS port 443 are separate.
	caps := make(map[string]bool)
	for k := range status.Self.CapMap {
		caps[k] = true
	}
	for _, k := range status.Self.Capabilities {
		caps[k] = true
	}
	if len(caps) == 0 {
		ts.StatusText = "Funnel status unknown"
		return
	}
	if !caps["funnel"] || !caps["https"] {
		ts.StatusText = "Funnel authorization required"
		return
	}
	for cap := range caps {
		if ports, ok := strings.CutPrefix(cap, "https://tailscale.com/cap/funnel-ports?ports="); ok && !strings.Contains(","+ports+",", ",443,") {
			ts.StatusText = "Funnel port 443 unavailable"
			return
		}
	}
	ts.StatusText = "Ready to share"
	ts.Ready = true
}

// Account commands affect the entire PC. Never run one during capture or
// overlap login, logout and a profile switch.
func (a *App) accountIdle() error {
	if status := a.srv.State().Status; status != "idle" && status != "error" {
		return errors.New("stop the stream before changing Tailscale accounts")
	}
	return nil
}

func (a *App) SwitchTailscaleAccount(id string) error {
	if !a.accountMu.TryLock() {
		return errors.New("another account action is in progress")
	}
	defer a.accountMu.Unlock()
	if err := a.accountIdle(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	if id == "" || strings.HasPrefix(id, "-") {
		return errors.New("invalid profile")
	}
	for _, p := range listProfiles(ctx) {
		if p.ID != id || p.Selected {
			continue
		}
		if err := tailscaleCommand(ctx, "switch", id).Run(); err != nil {
			return fmt.Errorf("could not switch accounts. Open Tailscale to reconnect: %w", err)
		}
		return nil
	}
	return errors.New("profile is no longer available. Refresh accounts")
}

func (a *App) LogoutTailscale() error {
	if !a.accountMu.TryLock() {
		return errors.New("another account action is in progress")
	}
	defer a.accountMu.Unlock()
	if err := a.accountIdle(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	if err := tailscaleCommand(ctx, "logout").Run(); err != nil {
		return fmt.Errorf("could not sign out. Check the Tailscale app: %w", err)
	}
	return nil
}

func (a *App) CancelTailscaleLogin() {
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	if a.cancelLogin != nil {
		a.cancelLogin()
	}
}

// Send the browser link while the command is running. Keep the command alive
// until the browser flow completes, the user cancels, or the deadline expires.
func (a *App) AuthorizeTunnel(provider string) error {
	if provider != "tailscale" {
		return errors.New("only Tailscale requires sign-in")
	}
	if !a.accountMu.TryLock() {
		return errors.New("another account action is in progress")
	}
	defer a.accountMu.Unlock()
	if err := a.accountIdle(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	a.loginMu.Lock()
	a.cancelLogin = cancel
	a.loginMu.Unlock()
	defer func() {
		cancel()
		a.loginMu.Lock()
		a.cancelLogin = nil
		a.loginMu.Unlock()
	}()
	return runLogin(ctx, tailscaleCommand(ctx, "login"), func(link string) {
		runtime.EventsEmit(a.ctx, "tailscale:login", link)
	})
}

func runLogin(ctx context.Context, cmd *exec.Cmd, showLink func(string)) error {
	var once sync.Once
	var readers sync.WaitGroup
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	for _, scanner := range []*bufio.Scanner{bufio.NewScanner(stdout), bufio.NewScanner(stderr)} {
		readers.Go(func() {
			for scanner.Scan() {
				if link := tunnel.TailscaleAuthURL(scanner.Text()); link != "" {
					once.Do(func() { showLink(link) })
				}
			}
		})
	}
	readers.Wait()
	err = cmd.Wait()
	if ctx.Err() == context.Canceled {
		return errors.New("sign-in canceled")
	}
	if ctx.Err() == context.DeadlineExceeded {
		return errors.New("sign-in timed out. Try again or sign in from the Tailscale app")
	}
	if err != nil {
		return fmt.Errorf("Tailscale sign-in failed. Check the Tailscale app: %w", err)
	}
	return nil
}
