package gui

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestStatsTickerStopsBetweenSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var app App
		for range 5 {
			app.startStatsTicker()
			synctest.Wait()
			// Replacing a session must also stop its pending tick.
			app.startStatsTicker()
			synctest.Wait()
			app.stopStatsTicker()
			app.stopStatsTicker()
		}
		// No orphaned ticker should attempt to use the Wails runtime.
		time.Sleep(2 * time.Second)
	})
}
