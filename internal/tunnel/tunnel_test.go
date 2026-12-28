package tunnel

import (
	"strings"
	"testing"
)

func TestProviderCommandsAndURLs(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Visit https://login.tailscale.com/a/test", "https://login.tailscale.com/a/test"},
		{"https://login.tailscale.com.evil.example/a", ""},
		{"https://name@login.tailscale.com/a", ""},
		{"https://example.ts.net/", ""},
		{"http://login.tailscale.com/a", ""},
	} {
		if got := TailscaleAuthURL(tc.input); got != tc.want {
			t.Errorf("got %q for %q", got, tc.input)
		}
	}
	if !tsURLRe.MatchString("https://machine.example.ts.net/") || tsURLRe.MatchString("https://test.ts.net.example") {
		t.Fatal("Funnel hostname matching failed")
	}
	if got := strings.Join(cloudflareArgs(8080, "http2"), " "); got != "tunnel --url http://localhost:8080 --protocol http2" {
		t.Fatal(got)
	}
	if got := strings.Join(cloudflareArgs(8080, ""), " "); got != "tunnel --url http://localhost:8080" {
		t.Fatal(got)
	}
}

func TestParseCloudflaredURL(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		wantURL string
		wantOK  bool
	}{
		{
			name:    "typical output line",
			line:    "2026-03-24T12:00:00Z INF |  https://random-slug.trycloudflare.com",
			wantURL: "https://random-slug.trycloudflare.com",
			wantOK:  true,
		},
		{
			name:    "connector URL line",
			line:    "2026-03-24T12:00:00Z INF +---------------------------------------------------+",
			wantURL: "",
			wantOK:  false,
		},
		{
			name:    "no URL",
			line:    "some random log line without a URL",
			wantURL: "",
			wantOK:  false,
		},
		{
			name:    "empty line",
			line:    "",
			wantURL: "",
			wantOK:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, ok := ParseCloudflaredURL(tt.line)
			if ok != tt.wantOK {
				t.Errorf("ok=%v, want %v", ok, tt.wantOK)
			}
			if url != tt.wantURL {
				t.Errorf("url=%q, want %q", url, tt.wantURL)
			}
		})
	}
}
