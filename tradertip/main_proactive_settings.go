package main

import (
	"path/filepath"
	"tradertip/internal/proactive"
)

// Runs before creating a broker, resolving credentials or account directories.
func loadStartupProactiveSettings(dataDir string, on bool) (proactive.Settings, error) {
	if !on {
		return proactive.Settings{}, nil
	}
	return proactive.LoadSettings(filepath.Join(dataDir, "tune", "proactive.json"), true)
}

// A Sandbox dashboard must remain available to diagnose rejected research
// files. Never turn such a file into defaults or executable rules. LIVE and
// headless startup retain the strict refusal; Sandbox gets an entry-only hold.
func proactiveSettingsForRuntime(dataDir string, on, dashboard, sandbox, live bool) (proactive.Settings, bool, error) {
	s, err := loadStartupProactiveSettings(dataDir, on)
	if err != nil && dashboard && sandbox && !live {
		return s, true, nil
	}
	return s, false, err
}

func applyStartupProactiveSafety(e *Engine, s proactive.Settings, blocked bool) {
	if e != nil && blocked {
		e.HoldNewEntries("proactive startup: " + s.Evidence.Status + " / " + s.Evidence.Reason)
	}
}
