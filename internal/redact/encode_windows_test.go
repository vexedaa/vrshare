package redact

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vexedaa/vrshare/internal/config"
	"github.com/vexedaa/vrshare/internal/ffmpeg"
)

// Exercise the production FFmpeg filters with synthetic audio and a private
// temporary HLS directory. Never start the web server or a tunnel.
func TestRedactedEncoding(t *testing.T) {
	exe := os.Getenv("VRSHARE_TEST_REDACT_FFMPEG")
	if exe == "" {
		t.Skip("requires an interactive desktop and FFmpeg")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cfg := config.Default()
	cfg.Resolution = "1280x720"
	cfg.RedactProcesses = []string{"vrshare.exe"}
	source, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	dir := t.TempDir()
	args := ffmpeg.BuildRedactedArgs(cfg, "cpu", dir, time.Now(), source.Path, source.Bounds)
	outIdx := len(args) - 1
	args = append(args[:outIdx], "-frames:v", "90", args[outIdx])
	cmd := exec.CommandContext(ctx, exe, args...)
	w, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer w.Close()
		tick := time.NewTicker(time.Millisecond * 10)
		defer tick.Stop()
		pcm := make([]byte, 1920)
		for range tick.C {
			if _, err := w.Write(pcm); err != nil {
				return
			}
		}
	}()
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("encoding: %v %s", err, out)
	}
	t.Logf("3s encode took %s: %s", time.Since(start), out)
	playlist := filepath.Join(dir, "stream.m3u8")
	data, err := os.ReadFile(playlist)
	if err != nil || strings.Count(string(data), "#EXTINF:") < 2 {
		t.Fatalf("invalid playlist: %s, %v", data, err)
	}
	out, err = exec.CommandContext(ctx, exe, "-v", "error", "-i", playlist, "-map", "0:v", "-map", "0:a", "-f", "null", "-").CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Fatalf("decoding: %v %s", err, out)
	}
}
