package main

import (
	"bytes"
	"flag"
	"io"
	"strings"
	"testing"
)

func TestLaunchDefaultsToDesktop(t *testing.T) {
	cfg, err := parseLaunch(nil, io.Discard)
	if err != nil || cfg != nil {
		t.Fatalf("bare launch returned %v, %v", cfg, err)
	}
}

func TestNoImplicitStream(t *testing.T) {
	for _, args := range [][]string{
		{"--fps", "60"}, {"--audio"}, {"--tunnel", "tailscale"}, {"--port", "9090", "--monitor", "1"},
		{"--headless=false"}, {"--headless", "false"}, {"--headless", "--headless=false"},
		{"--audio-device", "--headless"}, {"--", "--headless"}, {"--headless", "--fps", "0"},
		{"--headless", "--unknown"}, {"unrecognized", "--headless"},
		{"--redact", "Chat.exe"}, {"--headless", "--redact", "*"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cfg, err := parseLaunch(args, io.Discard)
			if err == nil || cfg != nil {
				t.Fatalf("expected rejection, got %v, %v", cfg, err)
			}
		})
	}
}

func TestHelpNeverStreams(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"--headless", "-h"}} {
		var output bytes.Buffer
		cfg, err := parseLaunch(args, &output)
		if err != flag.ErrHelp || cfg != nil || !strings.Contains(output.String(), "--headless") {
			t.Fatalf("help returned %v, %v, %q", cfg, err, output.String())
		}
	}
}

func TestHeadlessOptIn(t *testing.T) {
	cfg, err := parseLaunch([]string{"--headless"}, io.Discard)
	if err != nil || cfg == nil || cfg.Port != 8080 || cfg.Tunnel != "" {
		t.Fatalf("defaults: %v, %v", cfg, err)
	}
	cfg, err = parseLaunch([]string{"--fps", "60", "--headless", "--port", "9090", "--audio=false", "--encoder", "cpu"}, io.Discard)
	if err != nil || cfg == nil || cfg.FPS != 60 || cfg.Port != 9090 || cfg.Audio || cfg.Encoder != "cpu" {
		t.Fatalf("custom: %v, %v", cfg, err)
	}
}

func TestRedactMultipleApps(t *testing.T) {
	cfg, err := parseLaunch([]string{"--headless", "--redact", "Chat.exe", "--redact", "Mail.exe"}, io.Discard)
	if err != nil || cfg == nil || strings.Join(cfg.RedactProcesses, ",") != "Chat.exe,Mail.exe" {
		t.Fatalf("redactions: %v, %v", cfg, err)
	}
}
