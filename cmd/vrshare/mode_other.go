//go:build !windows

package main

import "log"

func attachParentConsole() {}

func launchGUI() {
	log.Fatal("The desktop app requires Windows. Use --headless to start CLI streaming.")
}
