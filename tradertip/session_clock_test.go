//go:build go1.25

package main

import (
	"testing"
	"testing/synctest"
	"time"
)

// Run native component clocks, asynchronous workers and deadlines in the same
// session. The clock cannot be set through the engine or a client request.
func duringTestSession(t *testing.T, run func(*testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, time.November, 17, 14, 15, 0, 0, mskZone)))
		run(t)
	})
}
