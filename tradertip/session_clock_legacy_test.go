//go:build !go1.25

package main

import (
	"testing"
	"time"
)

// Go versions without testing/synctest can run the native positive controls
// during a session. A skipped case is reported explicitly outside that window.
func duringTestSession(t *testing.T, run func(*testing.T)) {
	t.Helper()
	now := time.Now().In(mskZone)
	if now.Hour() < 11 || now.Hour() >= 17 || now.Weekday() == time.Saturday || now.Weekday() == time.Sunday {
		t.Skip("native daytime fixture requires Go 1.25+ for a virtual session outside trading hours")
	}
	run(t)
}
