package gui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/vexedaa/vrshare/internal/server"
)

// Export only known event types and numerical counters. Do not copy arbitrary
// CLI output, which can contain login links, device names and local paths.
var safeEvent = regexp.MustCompile(`^(?:[0-9]{4}/[0-9]{2}/[0-9]{2} )?([0-9]{2}:[0-9]{2}:[0-9]{2}) +(Stream started|Stream stopped|Restarting capture|Capture restarted|Starting tunnel: (?:tailscale|cloudflare)|Tunnel URL:|Tunnel error:|Tunnel process exited unexpectedly|Stream URL:|Audio: (?:dropped|discarded) [0-9]+ (?:stale )?chunks|Audio: pipe write error|Audio: no capture packets for 150 ms, supplying silence|Audio: capture packets resumed|GPU scaling enabled|Using software scaling|FFmpeg: No new HLS segment for [0-9]+s|FFmpeg: Restarting FFmpeg|Encoder: (?:nvenc|cpu|amf|qsv), DDAgrab: (?:true|false)|Error:|FFmpeg: .*?More than [0-9]+ frames duplicated)`)
var duplicateCount = regexp.MustCompile(`More than [0-9]+ frames duplicated$`)

func diagnosticEvents(raw string) string {
	var out strings.Builder
	for line := range strings.SplitSeq(raw, "\n") {
		match := safeEvent.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		event := match[2]
		if duplicateCount.MatchString(event) {
			event = duplicateCount.FindString(event)
		}
		if event == "Tunnel URL:" {
			event = "Public URL issued"
		}
		if event == "Stream URL:" {
			event = "Local URL issued"
		}
		fmt.Fprintln(&out, match[1], strings.TrimSuffix(event, ":"))
	}
	if out.Len() == 0 {
		return "No matching events.\n"
	}
	return out.String()
}

// Read only a bounded tail of the current application's debug log.
func debugTail(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const limit = 256 << 10
	if info, err := f.Stat(); err == nil && info.Size() > limit {
		_, _ = f.Seek(-limit, io.SeekEnd)
	}
	data, _ := io.ReadAll(io.LimitReader(f, limit))
	return string(data)
}

func (a *App) DiagnosticReport(name string) (string, error) {
	var report strings.Builder
	report.WriteString("VRShare network diagnostics\nCurrent provider checks\n")
	for _, p := range checkTunnelProviders() {
		fmt.Fprintln(&report, p.Label, "·", p.StatusText)
	}
	var session string
	if name != "" {
		raw, err := server.ReadSessionLog(a.dataDir, name)
		if err != nil {
			return "", err
		}
		session = raw
	} else {
		var events strings.Builder
		for _, entry := range a.srv.LogEntries() {
			fmt.Fprintln(&events, entry.Time.Format("15:04:05"), entry.Message)
		}
		session = events.String()
	}
	report.WriteString("\nSelected session events\n" + diagnosticEvents(session))
	report.WriteString("\nCurrent app debug events (may include other sessions)\n" + diagnosticEvents(debugTail(filepath.Join(a.dataDir, "debug.log"))))
	return report.String(), nil
}

func (a *App) ExportDiagnostics(name string) (bool, error) {
	report, err := a.DiagnosticReport(name)
	if err != nil {
		return false, err
	}
	file, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title: "Export filtered VRShare logs", DefaultFilename: "VRShare-diagnostics.txt",
		Filters: []runtime.FileFilter{{DisplayName: "Text files", Pattern: "*.txt"}},
	})
	if err != nil || file == "" {
		return false, err
	}
	if err = os.WriteFile(file, []byte(report), 0600); err != nil {
		return false, err
	}
	return true, nil
}
