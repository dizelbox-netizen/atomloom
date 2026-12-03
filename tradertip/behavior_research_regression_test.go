package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/behavior"
)

func behaviorResearchFixture(t *testing.T, first time.Time) []behavior.Bar {
	t.Helper()
	bars := make([]behavior.Bar, 180)
	for i := range bars {
		bars[i] = behavior.Bar{Date: first.AddDate(0, 0, i), Open: 100, High: 102, Low: 99, Close: 101, Volume: 1000}
	}
	return bars
}

func behaviorResearchPrivateCWD(t *testing.T) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
}

func TestBehaviorResearchRegressionCannotReplaceActiveRules(t *testing.T) {
	behaviorResearchPrivateCWD(t)
	const active = "owner-selected active rules must remain byte-for-byte unchanged\n"
	if err := os.MkdirAll(filepath.Dir(behaviorRulesPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(behaviorRulesPath(), []byte(active), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveBehaviorCache("FIXTURE", behaviorResearchFixture(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))); err != nil {
		t.Fatal(err)
	}
	if _, err := runBehaviorStudy([]Stock{{Ticker: "FIXTURE"}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(behaviorRulesPath())
	if err != nil || string(got) != active {
		t.Error("research replaced owner-selected active rules")
	}
	if _, err := os.Stat("BEHAVIOR.md"); !os.IsNotExist(err) {
		t.Error("research published an unrelated CWD report")
	}
}

func TestBehaviorResearchRegressionFutureCacheCannotBecomeCandidate(t *testing.T) {
	behaviorResearchPrivateCWD(t)
	if err := saveBehaviorCache("FIXTURE", behaviorResearchFixture(t, time.Now().AddDate(1, 0, 0))); err != nil {
		t.Fatal(err)
	}
	if result, err := runBehaviorStudy([]Stock{{Ticker: "FIXTURE"}}, nil, nil); err == nil || result != nil {
		t.Fatal("future daily observations became a research candidate")
	}
}
