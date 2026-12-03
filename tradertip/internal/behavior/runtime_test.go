package behavior

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestBehaviorRuntimeReusesOnlyMatchingCheckedContext(t *testing.T) {
	original := readyRuntimeFixture(t)
	context := original.Context("SBER")
	records := map[string]RuntimeRecord{"SBER": {Status: "CONTEXT_READY", At: context.Evidence().At}}
	checked := map[string]*ContextSnapshot{"SBER": context}
	view, err := CaptureRuntimeWithContexts(original.Parameters(), records, checked)
	if err != nil || !bytes.Equal(original.Artifact(), view.Artifact()) {
		t.Fatal("checked context changed the wire artifact", err)
	}
	if view.Context("SBER") != context {
		t.Fatal("checked context was reconstructed")
	}
	passports, policy := original.Parameters().ConfigurationArtifacts()
	revised, err := CaptureParameters(bytes.Replace(passports, []byte(`"Momentum":0`), []byte(`"Momentum":1`), 1), policy)
	if err != nil || revised.PassportID("SBER") == original.Parameters().PassportID("SBER") {
		t.Fatal("unchanged passport fixture", err)
	}
	if _, err = CaptureRuntimeWithContexts(revised, records, checked); err == nil {
		t.Fatal("checked context from another passport was accepted")
	}
	records["SBER"] = RuntimeRecord{Status: "CONTEXT_READY", At: context.Evidence().At, Context: context.raw + " "}
	if _, err = CaptureRuntimeWithContexts(original.Parameters(), records, checked); err == nil {
		t.Fatal("checked context was detached from its original bytes")
	}
}

func readyRuntimeFixture(t *testing.T) *RuntimeSnapshot {
	t.Helper()
	p, rows, ev := manualContextFixture(t)
	c, e := CaptureContext(p, rows, nil, ev)
	if e != nil {
		t.Fatal(e)
	}
	s, e := CaptureRuntime(p, map[string]RuntimeRecord{"SBER": {Status: "CONTEXT_READY", At: ev.At, Context: string(c.Artifact())}})
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestBehaviorRuntimeReplaysActualPriorAndExpiry(t *testing.T) {
	s := readyRuntimeFixture(t)
	at := s.Context("SBER").Evidence().At
	priors, ids, e := s.PriorsAt(at)
	if e != nil || priors["SBER"] != (Prior{}) || ids["SBER"] == "" {
		t.Fatal(priors, ids, e)
	}
	priors, ids, e = s.PriorsAt(at.Add(trades.EntrySignalTTL))
	if e != nil || !priors["SBER"].VetoLong || !priors["SBER"].VetoShort || ids["SBER"] != "" {
		t.Fatal(priors, ids, e)
	}
	if _, _, e := s.PriorsAt(at.Add(-time.Nanosecond)); e == nil {
		t.Fatal("future observation transplanted")
	}
	holds, e := s.HoldsAt(at)
	if e != nil || len(holds) != 2 {
		t.Fatal(holds, e)
	}
	raw := s.Artifact()
	raw[0] = '!'
	if _, e := ParseRuntime(s.Artifact()); e != nil {
		t.Fatal(e)
	}
}
func TestBehaviorRuntimeUnknownAndBlockedAreNoTrade(t *testing.T) {
	p := runtimeParametersFixture(t)
	at := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, records := range []map[string]RuntimeRecord{nil, {"SBER": {Status: "CONTEXT_BLOCKED", Issue: "behavior_history_fetch_failed", At: at}}} {
		s, e := CaptureRuntime(p, records)
		if e != nil {
			t.Fatal(e)
		}
		priors, ids, e := s.PriorsAt(at)
		if e != nil || !priors["SBER"].VetoLong || !priors["SBER"].VetoShort || ids["SBER"] != "" {
			t.Fatal(priors, ids, e)
		}
		holds, e := s.HoldsAt(at)
		if e != nil || len(holds) != 3 {
			t.Fatal(holds, e)
		}
	}
}
func TestBehaviorRuntimeRejectsContextSwapAndUnsupportedClaims(t *testing.T) {
	s := readyRuntimeFixture(t)
	for _, name := range []string{"null-status", "missing-record", "ready-no-input", "extra", "arbitrary-issue", "future-unobserved"} {
		t.Run(name, func(t *testing.T) {
			var d runtimeDocument
			if json.Unmarshal(s.Artifact(), &d) != nil {
				t.Fatal("decode")
			}
			r := d.Records["SBER"]
			switch name {
			case "missing-record":
				delete(d.Records, "SBER")
			case "ready-no-input":
				r.Context = ""
				d.Records["SBER"] = r
			case "extra":
				d.Records["OTHER"] = r
			case "arbitrary-issue":
				r.Status = "CONTEXT_BLOCKED"
				r.Context = ""
				r.Issue = "file=/secret"
				d.Records["SBER"] = r
			case "future-unobserved":
				r.Status = "UNOBSERVED"
				r.Context = ""
				d.Records["SBER"] = r
			}
			raw, _ := json.Marshal(d)
			if name == "null-status" {
				raw = []byte(strings.Replace(string(raw), `"status":"CONTEXT_READY"`, `"status":null`, 1))
			}
			if _, e := ParseRuntime(raw); e == nil {
				t.Fatal("invalid runtime accepted")
			}
		})
	}
}
