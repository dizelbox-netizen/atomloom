package ai2runtime

import (
	"bytes"
	"math"
	"testing"
	"time"
)

func TestAI2UncertaintyBoundaryAndInvalidInputs(t *testing.T) {
	for _, v := range []struct {
		max, value float64
		block      bool
	}{{0, .15, false}, {.1, .1, false}, {.1, math.Nextafter(.1, 1), true}, {.1, -.1, true}, {-1, .1, true}, {math.NaN(), .1, true}, {math.Inf(1), .1, true}, {.1, math.NaN(), true}} {
		if Uncertain(v.max, v.value) != v.block {
			t.Fatal(v)
		}
	}
}
func TestAI2SnapshotCanonicalRulesAndNoSelfApproval(t *testing.T) {
	at := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	in := Inputs{Policy: BuiltinPolicy(.1), Display: `{"tickers":{"SBER":{"schema_version":"causal-v2","as_of":"2026-10-02T09:00:00Z","valid_until":"2026-10-02T09:30:00Z","validation_status":"complete","execution_approval":"approved","confidence":0.9,"direction":1,"meta_pass":true}}}`}
	s, e := Capture(in)
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := Parse(s.Artifact())
	if e != nil || parsed.ID() != s.ID() {
		t.Fatal(e)
	}
	r, e := s.At("SBER", at)
	if e != nil || r.CandidateEligible || r.Module.Fired || r.Forecast.Fired || r.ReleaseID != "" {
		t.Fatal(r, e)
	}
	if _, e := ParseRules(s.Rules().Artifact()); e != nil {
		t.Fatal(e)
	}
	in.Display = `{"tickers":{}}`
	next, e := Capture(in)
	if e != nil || next.ID() == s.ID() || next.Rules().ID() != s.Rules().ID() {
		t.Fatal("state/rules conflated", e)
	}
	for _, raw := range [][]byte{append(s.Artifact(), '\n'), bytes.Replace(s.Artifact(), []byte(`"trust":null`), []byte(`"trust":null,"executionAuthorized":true`), 1), bytes.Replace(s.Artifact(), []byte(`"currentIssue":""`), []byte(`"currentIssue":null`), 1)} {
		if _, e := Parse(raw); e == nil {
			t.Fatal("forged/incomplete state accepted")
		}
	}
}
