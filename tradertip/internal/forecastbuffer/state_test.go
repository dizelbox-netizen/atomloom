package forecastbuffer

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Snapshot, time.Time) {
	t.Helper()
	at := time.Date(2026, 9, 29, 9, 0, 0, 0, time.UTC)
	s, e := Capture(State{Tasks: map[string]*Task{"SBER": {Ticker: "SBER", Signal: "BUY", Score: .8, EntryAt: at, ExitAt: at.Add(time.Hour), Created: at.Add(-2 * time.Hour), AvailableAt: at.Add(-time.Hour), Source: "ai"}}})
	if e != nil {
		t.Fatal(e)
	}
	return s, at
}
func TestForecastBufferStateOwnershipRulesAndCanonicalParse(t *testing.T) {
	v, at := fixture(t)
	p, e := Parse(v.Artifact())
	if e != nil || p.ID() != v.ID() {
		t.Fatal(e)
	}
	state := v.State()
	state.Tasks["SBER"].Score = .1
	state.Held["SBER"] = 100
	if r, e := v.EntryAt("SBER", at, nil); e != nil || !r.Offered || r.Score != .8 {
		t.Fatal(r, e)
	}
	raw := v.Artifact()
	raw[0] = '!'
	if _, e := Parse(v.Artifact()); e != nil {
		t.Fatal(e)
	}
	if rules, e := ParseRules(v.Rules().Artifact()); e != nil || rules.ID() != v.Rules().ID() {
		t.Fatal(e)
	}
	for _, raw := range [][]byte{append(v.Artifact(), '\n'), bytes.Replace(v.Artifact(), []byte(`"held":{}`), []byte(`"held":null`), 1), bytes.Replace(v.Artifact(), []byte(`"authorityPresent":false`), []byte(`"authorityPresent":null`), 1), bytes.Replace(v.Artifact(), []byte(`"scope":"advisory_queue_state"`), []byte(`"scope":"advisory_queue_state","executionAuthorized":true`), 1)} {
		if _, e := Parse(raw); e == nil {
			t.Fatal("incomplete or forged state accepted")
		}
	}
}
func TestForecastBufferEntryBoundaryReceiptAndAuthority(t *testing.T) {
	v, at := fixture(t)
	for _, test := range []struct {
		at    time.Time
		yes   bool
		issue string
	}{{at.Add(-time.Nanosecond), false, "buffer_entry_deferred"}, {at, true, ""}, {at.Add(EntryWindow), true, ""}, {at.Add(EntryWindow + time.Nanosecond), false, "buffer_entry_window_expired"}} {
		r, e := v.EntryAt("SBER", test.at, nil)
		if e != nil || r.Offered != test.yes || r.Issue != test.issue {
			t.Fatal(r, e)
		}
	}
	s := v.State()
	s.Tasks["SBER"].AvailableAt = at.Add(time.Minute)
	future, e := Capture(s)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := future.EntryAt("SBER", at, nil); e == nil {
		t.Fatal("receipt moved into past")
	}
	s = v.State()
	s.Tasks["SBER"].Source = "ai2"
	s.Tasks["SBER"].ValidUntil = at.Add(20 * time.Minute)
	s.Tasks["SBER"].AuthorityPresent = true
	ai2, e := Capture(s)
	if e != nil {
		t.Fatal(e)
	}
	r, e := ai2.EntryAt("SBER", at, nil)
	if e != nil || r.Offered || r.Issue != "buffer_ai2_authority_unobserved" {
		t.Fatal(r, e)
	}
	no, yes := false, true
	r, e = ai2.EntryAt("SBER", at, &no)
	if e != nil || r.Offered {
		t.Fatal(r, e)
	}
	r, e = ai2.EntryAt("SBER", at, &yes)
	if e != nil || !r.Offered {
		t.Fatal(r, e)
	}
	r, e = ai2.EntryAt("SBER", at.Add(20*time.Minute), &yes)
	if e != nil || r.Offered || r.Issue != "buffer_original_forecast_expired" {
		t.Fatal(r, e)
	}
}
func TestForecastBufferFeedChronologyPriorityAndNoImplicitAuthority(t *testing.T) {
	v, at := fixture(t)
	plan := &Plan{Signal: "BUY", Score: .9, Entry: at.Add(time.Hour).Format(time.RFC3339), Exit: at.Add(2 * time.Hour).Format(time.RFC3339), Reason: "new"}
	fresh, step, e := v.Feed("SBER", plan, at, at.Add(10*time.Second), "ai")
	if e != nil || step.Disposition != "REPLACE" {
		t.Fatal(step, e)
	}
	before := fresh.Artifact()
	old, step, e := fresh.Feed("SBER", &Plan{Signal: "HOLD"}, at.Add(-time.Second), at.Add(11*time.Second), "ai")
	if e != nil || step.Issue != "buffer_feed_older_than_current" || !bytes.Equal(old.Artifact(), before) {
		t.Fatal(step, e)
	}
	weaker := *plan
	weaker.Score = .2
	other, step, e := fresh.Feed("SBER", &weaker, at.Add(time.Second), at.Add(time.Second), "ai2")
	if e != nil || step.Disposition != "KEEP" || other.State().Tasks["SBER"].Source != "ai" {
		t.Fatal(step, e)
	}
	cancelled, step, e := fresh.Feed("SBER", &Plan{Signal: "BUY", Issue: "future"}, at.Add(time.Second), at.Add(2*time.Second), "ai")
	if e != nil || step.Disposition != "DELETE" || cancelled.State().Tasks["SBER"] != nil {
		t.Fatal(step, e)
	}
	_, step, e = fresh.Feed("SBER", plan, at, at.Add(-time.Second), "ai")
	if e != nil || step.TouchFeed {
		t.Fatal("backwards receipt mutated state", step, e)
	}
}
func TestForecastBufferExitLongAndExistingShortCoverRemainReductions(t *testing.T) {
	v, at := fixture(t)
	s := v.State()
	s.Held["SBER"] = 10
	v, _ = Capture(s)
	out, e := v.ExitsAt(at.Add(time.Hour), map[string]float64{"SBER": 99}, map[string]float64{"SBER": 100})
	if e != nil || len(out) != 0 {
		t.Fatal(out, e)
	}
	out, e = v.ExitsAt(at.Add(time.Hour), map[string]float64{"SBER": 101}, map[string]float64{"SBER": 100})
	if e != nil || len(out) != 1 || out[0].Buy || out[0].Shares != 10 {
		t.Fatal(out, e)
	}
	s.Tasks["SBER"].Signal = "SELL"
	s.Held["SBER"] = -5
	v, _ = Capture(s)
	out, e = v.ExitsAt(at.Add(time.Hour), map[string]float64{"SBER": 99}, map[string]float64{"SBER": 100})
	if e != nil || len(out) != 1 || !out[0].Buy || !out[0].Short || out[0].Shares != 5 {
		t.Fatal(out, e)
	}
	// Callback presence and an expired AI2 entry do not disable a scheduled reduction.
	s.Tasks["SBER"].Source = "ai2"
	s.Tasks["SBER"].ValidUntil = at.Add(time.Minute)
	v, _ = Capture(s)
	out, e = v.ExitsAt(at.Add(time.Hour), nil, nil)
	if e != nil || len(out) != 1 {
		t.Fatal(out, e)
	}
}
func TestForecastBufferTransitionOwnsAllReturnedState(t *testing.T) {
	v, at := fixture(t)
	p := &Plan{Signal: "BUY", Score: .9, Entry: at.Add(time.Hour).Format(time.RFC3339)}
	next, step, e := v.Feed("SBER", p, at, at, "ai")
	if e != nil {
		t.Fatal(e)
	}
	step.Task.Score = .1
	p.Score = .2
	raw, _ := json.Marshal(next.State().Tasks["SBER"])
	if !bytes.Contains(raw, []byte(`"score":0.9`)) {
		t.Fatal(string(raw))
	}
}
