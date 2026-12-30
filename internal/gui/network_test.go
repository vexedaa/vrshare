package gui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vexedaa/vrshare/internal/config"
	"github.com/vexedaa/vrshare/internal/server"
)

func TestLoginWaitsForBrowser(t *testing.T) {
	if os.Getenv("VRSHARE_LOGIN_HELPER") == "1" {
		fmt.Fprintln(os.Stderr, "https://login.tailscale.com/a/example")
		fmt.Println("https://login.tailscale.com/a/example")
		time.Sleep(15 * time.Second)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoginWaitsForBrowser$")
	cmd.Env = append(os.Environ(), "VRSHARE_LOGIN_HELPER=1")
	links := make(chan string, 2)
	done := make(chan error, 1)
	go func() { done <- runLogin(ctx, cmd, func(url string) { links <- url }) }()
	select {
	case link := <-links:
		if link != "https://login.tailscale.com/a/example" {
			t.Fatal("unexpected sign-in URL")
		}
	case <-ctx.Done():
		t.Fatal("no sign-in event")
	}
	select {
	case err := <-done:
		t.Fatalf("command exited before browser completion: %v", err)
	case <-links:
		t.Fatal("sign-in page opened twice")
	case <-time.After(75 * time.Millisecond):
	}
	cancel()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("cancel failed: %v", err)
	}
}

func TestTailscaleReadiness(t *testing.T) {
	for _, tc := range []struct {
		name, data, status string
		signed, ready      bool
	}{
		{"signed out", `{"BackendState":"NeedsLogin"}`, "Signed out", false, false},
		{"offline", `{"BackendState":"Stopped"}`, "Disconnected", true, false},
		{"no permission", `{"BackendState":"Running","Self":{"Capabilities":["https"]}}`, "Funnel authorization required", true, false},
		{"no HTTPS", `{"BackendState":"Running","Self":{"CapMap":{"funnel":null}}}`, "Funnel authorization required", true, false},
		{"wrong port", `{"BackendState":"Running","Self":{"Capabilities":["funnel","https","https://tailscale.com/cap/funnel-ports?ports=8443"]}}`, "Funnel port 443 unavailable", true, false},
		{"ready", `{"BackendState":"Running","Self":{"CapMap":{"funnel":null,"https":null},"UserID":123},"User":{"123":{"LoginName":"test@example.com"}}}`, "Ready to share", true, true},
		{"unknown", `{"BackendState":"Running","Self":{}}`, "Funnel status unknown", true, false},
		{"invalid", "bad", "Cannot reach Tailscale", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s TunnelProviderStatus
			s.readStatus([]byte(tc.data))
			if s.Authorized != tc.signed || s.Ready != tc.ready || s.StatusText != tc.status {
				t.Fatalf("unexpected provider state %+v", s)
			}
			if tc.ready && s.Account != "test@example.com" {
				t.Fatal("missing account")
			}
		})
	}
}

func TestPresetPreservesNetworkAndRedactions(t *testing.T) {
	cfg := config.Default()
	cfg.RedactProcesses = []string{"Discord.exe", "Signal.exe"}
	cfg.Port = 8181
	cfg.Tunnel = "cloudflare"
	cfg.CloudflareProtocol = "http2"
	app := App{srv: server.New(cfg), dataDir: t.TempDir()}
	preset := config.Default()
	preset.FPS = 60
	preset.Tunnel = "tailscale"
	if err := app.SavePreset("demo", preset); err != nil {
		t.Fatal(err)
	}
	result, err := app.LoadPreset("demo")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := server.LoadConfig(app.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FPS = 60
	if !reflect.DeepEqual(result, cfg) || !reflect.DeepEqual(saved, cfg) || !reflect.DeepEqual(app.GetConfig(), cfg) {
		t.Fatal("preset changed network or redactions, or failed to apply video")
	}
}

func TestLocalLinkCannotBeProbed(t *testing.T) {
	app := App{srv: server.New(config.Default())}
	if err := app.CheckShareLink(); err == nil {
		t.Fatal("idle link was probed")
	}
}

func TestDiagnosticEventsAreAllowlisted(t *testing.T) {
	raw := "12:34:01  Stream URL: http://192.168.0.1:8080/stream.m3u8\n" +
		"12:34:02  Tunnel URL: https://private.name.ts.net/stream.m3u8\n" +
		"12:34:03  FFmpeg: command user@example.com More than 1000 frames duplicated\n" +
		"2026/12/28 12:34:04 Audio: dropped 456 chunks (FFmpeg not reading fast enough)\n" +
		"12:34:05  Tunnel error: https://login.tailscale.com/a/private\n" +
		"12:34:06  FFmpeg found: C:\\Users\\private\\bin\\ffmpeg.exe"
	got := diagnosticEvents(raw)
	for _, secret := range []string{"192.168", "private", "example.com", "https://", "Users", "ffmpeg.exe"} {
		if strings.Contains(got, secret) {
			t.Errorf("private value leaked: %s", secret)
		}
	}
	for _, event := range []string{"Local URL issued", "Public URL issued", "1000 frames duplicated", "dropped 456 chunks", "Tunnel error"} {
		if !strings.Contains(got, event) {
			t.Errorf("missing event %s", event)
		}
	}
}

func TestInstalledProviders(t *testing.T) {
	if os.Getenv("VRSHARE_CHECK_PROVIDERS") != "1" {
		t.Skip("optional read-only integration check")
	}
	result := checkTunnelProviders()
	ts := result[1]
	t.Logf("Cloudflare: %s, Tailscale: %s, profiles: %d", result[0].StatusText, ts.StatusText, len(ts.Profiles))
	if ts.Ready && (!ts.Authorized || ts.Account == "") {
		t.Fatal("missing active account")
	}
}

func TestRecoveryDiagnostics(t *testing.T) {
	got := diagnosticEvents("11:30:00  FFmpeg: No new HLS segment for 6s. Stopping stalled encoder. private\n11:30:01  Audio: capture packets resumed private\n11:30:02  FFmpeg: Restarting FFmpeg (attempt 1/2) private")
	if got != "11:30:00 FFmpeg: No new HLS segment for 6s\n11:30:01 Audio: capture packets resumed\n11:30:02 FFmpeg: Restarting FFmpeg\n" {
		t.Fatal(got)
	}
}
