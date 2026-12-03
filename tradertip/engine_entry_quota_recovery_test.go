package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
)

// A partial checkpoint can retain positions even if one of its quota counters
// is missing. A zero counter is usable only when it was actually recorded.
func TestEntryQuotaIncompleteCountersAtSubmission(t *testing.T) {
	for _, missing := range []string{"count", "attempts"} {
		t.Run(missing, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &identityBroker{t: t, path: path}
			now := time.Now()
			q := map[string]any{"version": 1, "day": now.In(risk.MSK).Format("2006-01-02"), "count": 0, "attempts": 0}
			delete(q, missing)
			raw, err := json.Marshal(map[string]any{"entryQuota": q})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			e := recoveryEngine(t, path, b, nil)
			e.cfg.MaxEntriesDay, e.cfg.MaxEntryAttemptsDay = 1, 1
			e.RestoreState()
			err = e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil)
			if err == nil || len(b.requests) != 0 {
				t.Fatalf("incomplete quota (%s missing) permitted a new entry: requests=%d err=%v", missing, len(b.requests), err)
			}
			if !e.entryQuotaExhausted(now) {
				t.Fatal("incomplete quota needs today's hold")
			}
			if err := e.saveStateSerial(); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, b, nil)
			r.cfg.MaxEntriesDay = 1
			r.RestoreState()
			if !r.entryQuotaExhausted(now) || r.entryQuotaExhausted(now.AddDate(0, 0, 1)) {
				t.Fatal("quota hold was lost at restart or failed to roll over")
			}
		})
	}
}

func TestLostCheckpointAfterUnfilledAdmissionDoesNotRestoreUnusedBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntriesDay = 1
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 || e.entryCountSnapshot() != 1 {
		t.Fatal("expected one admitted order")
	}
	history, err := readSubmissionHistory(path + ".submissions.jsonl")
	if err != nil || len(history) != 1 || history[0].Completion == nil || history[0].Completion.BrokerOrderID == "" {
		t.Fatal("missing recorded exchange admission", err)
	}
	if st, err := os.Stat(path + ".fills.jsonl"); err == nil && st.Size() != 0 || err != nil && !os.IsNotExist(err) {
		t.Fatal("fixture requires an unfilled order", err)
	}
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntriesDay = 1
	r.RestoreState()
	if err := r.saveStateSerial(); err == nil {
		t.Fatal("lost checkpoint overwritten despite submission history")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("missing checkpoint was recreated", err)
	}
	r.RestoreState()
	err = r.place(context.Background(), Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil)
	if err == nil || len(b.requests) != 1 {
		t.Fatalf("lost checkpoint permitted an additional order: requests=%d err=%v", len(b.requests), err)
	}
}

func TestEntryQuotaDecodeRecordedAndAbsentValues(t *testing.T) {
	at := time.Date(2026, 11, 16, 11, 30, 0, 0, risk.MSK)
	for _, tc := range []struct {
		name, fields    string
		count, attempts int
		unknown         bool
	}{
		{"explicit zeros", `"count":0,"attempts":0`, 0, 0, false},
		{"known count", `"count":4`, 4, 0, true},
		{"known attempts", `"attempts":5`, 0, 5, true},
		{"saved hold", `"count":1,"attempts":2,"unknown":true`, 1, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"entryQuota":{"version":1,"day":"2026-11-16","lastAttempt":%q,%s}}`, at.Format(time.RFC3339), tc.fields)
			st, err := decodeEngineCheckpoint([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			e := &Engine{}
			e.restoreEntryQuotaLocked(st.EntryQuota, at)
			if e.entryCount != tc.count || e.entryAttempts != tc.attempts || e.entryCountUnknown != tc.unknown || !e.lastEntryAttempt.Equal(at) {
				t.Fatal("recovered history differs from recorded fields", st.EntryQuota)
			}
		})
	}
	for _, fields := range []string{`"count":null`, `"attempts":null`, `"count":"0"`, `"attempts":1.5`, `"future":0`, `"count":1,"Count":0`} {
		if _, err := decodeEngineCheckpoint([]byte(`{"entryQuota":{` + fields + `}}`)); err == nil {
			t.Errorf("accepted invalid quota fields %s", fields)
		}
	}
}

func TestEntryQuotaRecoveredPositionCanBeReduced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntriesDay = 1
	e.RestoreState()
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 2, Price: 100}, nil); err != nil {
		t.Fatal("first order in empty directory", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]json.RawMessage
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	var quota map[string]json.RawMessage
	if err := json.Unmarshal(st["entryQuota"], &quota); err != nil {
		t.Fatal(err)
	}
	delete(quota, "count")
	st["entryQuota"], err = json.Marshal(quota)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntriesDay = 1
	r.RestoreState()
	if !r.entryQuotaExhausted(time.Now()) {
		t.Fatal("missing quota hold")
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 1, Price: 100}, nil); err != nil || b.sells != 1 {
		t.Fatal("confirmed long position could not be reduced", err, b.sells)
	}
}

func TestEntryQuotaObservationRespectsLimitsAndDayWithoutMutation(t *testing.T) {
	now := time.Now().In(risk.MSK)
	for _, tc := range []struct {
		name          string
		cfg           EngineConfig
		offset        int
		unknown, want bool
	}{
		{"accepted", EngineConfig{MaxEntriesDay: 1}, 0, true, true},
		{"attempts", EngineConfig{MaxEntryAttemptsDay: 1}, 0, true, true},
		{"spacing", EngineConfig{MinEntryInterval: time.Minute}, 0, true, true},
		{"no limits", EngineConfig{}, 0, true, false},
		{"known", EngineConfig{MaxEntriesDay: 1}, 0, false, false},
		{"next session", EngineConfig{MaxEntriesDay: 1}, -1, true, false},
		{"backward clock", EngineConfig{MaxEntriesDay: 1}, 1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			day := now.AddDate(0, 0, tc.offset).Format("2006-01-02")
			e := &Engine{cfg: tc.cfg, entryCountDay: day, entryCountUnknown: tc.unknown, entryAttempts: 3}
			d := &dashboard{eng: e}
			v := d.executionStatus()
			found := false
			for _, r := range v.Restrictions {
				if r.Scope == "*" && r.Code == "ENTRY_QUOTA_HISTORY_UNKNOWN" {
					found = true
				}
			}
			headline := tradeStatusObserved(e, false, cycleObservation{}, now)
			if found != tc.want || strings.Contains(headline, "до сверки дневной истории заявок") != tc.want || e.entryCountDay != day || e.entryAttempts != 3 || e.entryCountUnknown != tc.unknown {
				t.Fatalf("unexpected observation: %+v %q", v, headline)
			}
		})
	}
}
