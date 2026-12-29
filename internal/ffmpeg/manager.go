package ffmpeg

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vexedaa/vrshare/internal/hls"
)

const aboveNormalPriorityClass = 0x00008000 // ABOVE_NORMAL_PRIORITY_CLASS process creation flag

type Manager struct {
	FFmpegPath     string
	SegmentDir     string
	MaxRestarts    int
	RestartDelay   time.Duration
	StderrWriter   io.Writer    // optional: receives FFmpeg stderr output
	LogFunc        func(string) // optional: receives log messages for session log
	BeforeStart    func()       // optional: runs right before every FFmpeg launch, restarts included
	OnStart        func(int)    // optional: observes the PID of each successful launch
	StartupTimeout time.Duration
	StallTimeout   time.Duration
	OnPublication  func(time.Time)
	restartCount   int
	cmd            *exec.Cmd
}

func NewManager(ffmpegPath, segmentDir string) *Manager {
	return &Manager{
		FFmpegPath:     ffmpegPath,
		SegmentDir:     segmentDir,
		MaxRestarts:    5,
		StartupTimeout: 15 * time.Second,
		StallTimeout:   6 * time.Second,
		RestartDelay:   2 * time.Second,
	}
}

// FindFFmpeg looks for ffmpeg in these locations (in order):
//  1. Bundled alongside the executable (installed by our installer)
//  2. ~/.vrshare/ffmpeg/ (downloaded via GUI)
//  3. System PATH
func FindFFmpeg() (string, error) {
	// Check alongside the executable first (bundled/installed)
	if exePath, err := os.Executable(); err == nil {
		bundleDir := filepath.Join(filepath.Dir(exePath), "ffmpeg")
		if path, err := findFFmpegInDir(bundleDir); err == nil {
			return path, nil
		}
	}

	// Check user cache dir (downloaded via GUI)
	cacheDir := defaultCacheDir()
	if path, err := findFFmpegInDir(cacheDir); err == nil {
		return path, nil
	}

	// Fall back to PATH
	path, err := exec.LookPath("ffmpeg")
	if err == nil {
		return path, nil
	}

	return "", fmt.Errorf("ffmpeg not found in %s, ./ffmpeg/, or on PATH", cacheDir)
}

func findFFmpegInDir(dir string) (string, error) {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("ffmpeg not found in %s", dir)
}

func defaultCacheDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".vrshare", "ffmpeg")
	}
	return filepath.Join(home, ".vrshare", "ffmpeg")
}

func (m *Manager) EnsureSegmentDir() error {
	return os.MkdirAll(m.SegmentDir, 0755)
}

// Run starts FFmpeg with the given args. If audioPipe is non-nil, it is
// attached as stdin so FFmpeg can read raw PCM audio from pipe:0.
func (m *Manager) Run(ctx context.Context, args []string, audioPipe *os.File) error {
	if err := m.EnsureSegmentDir(); err != nil {
		return fmt.Errorf("creating segment dir: %w", err)
	}

	m.logf("FFmpeg command: %s %s", m.FFmpegPath, strings.Join(args, " "))

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Capture stderr in a buffer so we can report it on crash,
		// while also forwarding to StderrWriter for live parsing.
		var stderrBuf stderrCapture
		stderrBuf.limit = 4096
		if m.StderrWriter != nil {
			stderrBuf.forward = m.StderrWriter
		}

		if m.BeforeStart != nil {
			m.BeforeStart()
		}

		previous := hls.LatestSegment(m.SegmentDir)
		child, cancel := context.WithCancel(ctx)
		m.cmd = exec.CommandContext(child, m.FFmpegPath, args...)
		// Above-normal priority: while a game loads the CPU, a normal-priority
		// FFmpeg is starved for seconds at a time and the stream stalls.
		m.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: aboveNormalPriorityClass}
		m.cmd.Stderr = &stderrBuf
		if audioPipe != nil {
			m.cmd.Stdin = audioPipe
		}

		log.Printf("Starting FFmpeg: %s %v", m.FFmpegPath, args)
		err := m.cmd.Start()
		if err == nil {
			if m.OnStart != nil {
				m.OnStart(m.cmd.Process.Pid)
			}
			// Join the monitor before starting another child. Only this child
			// is cancelled, so the audio pipe and public URL survive recovery.
			watched := make(chan bool, 1)
			go func() { watched <- m.watch(child, previous, cancel) }()
			err = m.cmd.Wait()
			cancel()
			if <-watched {
				err = fmt.Errorf("no new HLS segment")
			}
		}
		cancel()

		if ctx.Err() != nil {
			return ctx.Err()
		}

		// A live stream has no normal EOF. Even a clean child exit with an
		// active context needs recovery, or viewers keep the final playlist.
		if err == nil {
			err = fmt.Errorf("unexpected end of live input")
		}
		errDetail := strings.TrimSpace(stderrBuf.String())
		if errDetail != "" {
			m.logf("FFmpeg stderr: %s", errDetail)
		}
		log.Printf("FFmpeg exited with error: %v", err)
		if !m.shouldRestart() {
			return fmt.Errorf("FFmpeg stopped after %d retries: %w", m.restartCount, err)
		}
		m.recordRestart()
		m.logf("Restarting FFmpeg (attempt %d/%d)", m.restartCount, m.MaxRestarts)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.RestartDelay):
		}
	}
}

func (m *Manager) watch(ctx context.Context, last string, cancel context.CancelFunc) bool {
	if m.StallTimeout <= 0 || m.StartupTimeout <= 0 {
		return false
	}
	ticker := time.NewTicker(min(200*time.Millisecond, max(time.Millisecond, m.StallTimeout/3)))
	defer ticker.Stop()
	since, limit := time.Now(), m.StartupTimeout
	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			name := hls.LatestSegment(m.SegmentDir)
			now := time.Now()
			if name != "" && name != last {
				last, since, limit = name, now, m.StallTimeout
				if m.OnPublication != nil {
					m.OnPublication(now)
				}
			} else if now.Sub(since) >= limit && ctx.Err() == nil {
				m.logf("No new HLS segment for %s. Stopping stalled encoder.", limit)
				cancel()
				return true
			}
		}
	}
}

func (m *Manager) shouldRestart() bool {
	return m.restartCount < m.MaxRestarts
}

func (m *Manager) recordRestart() {
	m.restartCount++
}

func (m *Manager) Stop() {
	if m.cmd != nil && m.cmd.Process != nil {
		m.cmd.Process.Kill()
	}
}

func (m *Manager) Cleanup() {
	os.RemoveAll(m.SegmentDir)
}

func (m *Manager) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Println(msg)
	if m.LogFunc != nil {
		m.LogFunc(msg)
	}
}

// stderrCapture captures stderr output (up to a limit) while optionally
// forwarding to another writer. Used to include stderr in error messages
// when FFmpeg crashes before producing any progress output.
type stderrCapture struct {
	mu      sync.Mutex
	buf     []byte
	limit   int
	forward io.Writer
}

func (s *stderrCapture) Write(p []byte) (int, error) {
	s.mu.Lock()
	if len(s.buf) < s.limit {
		remaining := s.limit - len(s.buf)
		n := len(p)
		if n > remaining {
			n = remaining
		}
		s.buf = append(s.buf, p[:n]...)
	}
	s.mu.Unlock()

	// Forwarding is best-effort: os/exec closes FFmpeg's stderr pipe at the
	// first Write that fails, so a failing forward writer must not fail this one.
	if s.forward != nil {
		s.forward.Write(p)
	}
	return len(p), nil
}

func (s *stderrCapture) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.buf)
}
