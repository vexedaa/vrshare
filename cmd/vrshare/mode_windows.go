//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/vexedaa/vrshare/frontend"
	"github.com/vexedaa/vrshare/internal/gui"
)

var procAttachConsole = syscall.NewLazyDLL("kernel32.dll").NewProc("AttachConsole")

// attachParentConsole attaches to the parent process's console so that
// CLI output works when the binary is built with -H=windowsgui.
func attachParentConsole() {
	const ATTACH_PARENT_PROCESS = ^uint32(0) // (DWORD)-1
	r, _, _ := procAttachConsole.Call(uintptr(ATTACH_PARENT_PROCESS))
	if r == 0 {
		return
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err == nil {
		os.Stdout = out
		os.Stderr = out
	}
}

func launchGUI() {
	defer writeCrashLog()

	app := gui.NewApp()

	err := wails.Run(&options.App{
		Title:     "VRShare",
		Width:     900,
		Height:    600,
		MinWidth:  700,
		MinHeight: 400,
		AssetServer: &assetserver.Options{
			Assets: frontend.Assets,
		},
		OnStartup:     app.Startup,
		OnShutdown:    app.Shutdown,
		OnBeforeClose: app.BeforeClose,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			Messages: &windows.Messages{
				InstallationRequired: "VRShare requires the WebView2 runtime.",
				Webview2NotInstalled: "WebView2 is not installed on your system.\nVRShare needs it to display its interface.\n\nClick OK to download and install it automatically.",
				MissingRequirements:  "VRShare is missing a required component.",
				Error:                "An error occurred while starting VRShare",
				FailedToInstall:      "WebView2 installation failed.\nPlease install it manually from:\nhttps://developer.microsoft.com/en-us/microsoft-edge/webview2/",
				DownloadPage:         "https://developer.microsoft.com/en-us/microsoft-edge/webview2/",
				PressOKToInstall:     "Press OK to install the WebView2 runtime, or Cancel to exit.",
				ContactAdmin:         "If the problem persists, please open an issue at https://github.com/vexedaa/vrshare/issues",
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// writeCrashLog catches panics and writes a crash log to ~/.vrshare/logs/.
func writeCrashLog() {
	r := recover()
	if r == nil {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		panic(r) // can't log, re-panic
	}
	logsDir := filepath.Join(home, ".vrshare", "logs")
	os.MkdirAll(logsDir, 0755)
	name := fmt.Sprintf("crash-%s.log", time.Now().Format("2006-01-02_15-04-05"))
	f, err := os.Create(filepath.Join(logsDir, name))
	if err != nil {
		panic(r)
	}
	defer f.Close()
	fmt.Fprintf(f, "VRShare crashed at %s\n\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(f, "Panic: %v\n\n", r)
	fmt.Fprintf(f, "Stack trace:\n%s\n", debug.Stack())
	log.Printf("Crash log written to %s", filepath.Join(logsDir, name))
}
