package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strategy"
)

func rootCalendar(t *testing.T, at time.Time, endHours int) *sessioncalendar.Calendar {
	t.Helper()
	h := sha256.Sum256([]byte("root synthetic calendar"))
	r := sessioncalendar.Record{Day: at.In(mskZone).Format("2006-01-02"), PublishedAt: at.Add(-2 * time.Hour), KnownAt: at.Add(-time.Hour), SourceURL: "https://example.test/root-calendar", SourceSHA256: hex.EncodeToString(h[:]),
		Phases: []sessioncalendar.Phase{{From: at, Until: at.Add(time.Duration(endHours) * time.Hour), Mode: sessioncalendar.Continuous}}}
	b, _ := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{r}})
	c, e := sessioncalendar.Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestCalendarResearchMissingDeclarationIsRecordedAndNeverEvaluatesStrategy(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	p.Intraday = true
	store, _ := basketRegistryStore(t)
	calls := 0
	r := runBasketRecordedExperiment(store, raw, basketRequestControl{&calls}, stocks, p)
	if calls != 0 || r.Full.InputError == "" || r.Dates != 0 || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "REJECTED" {
		t.Fatal("missing calendar reached research strategy", calls, r.Full.InputError, r.Attempt)
	}
	i, e := store.Inspect(r.Attempt.ID)
	if e != nil || i.Inputs == nil {
		t.Fatal("calendar rejection lost captured inputs", e)
	}
	parameters, e := store.Object(i.Inputs.Objects["parameters"])
	if e != nil {
		t.Fatal(e)
	}
	var captured map[string]interface{}
	json.Unmarshal(parameters, &captured)
	if captured["RequireSessionCalendar"] != true {
		t.Fatal("mandatory calendar was not frozen before evaluation")
	}
}

func TestCalendarResearchDeclarationBindsCacheProfileAndRejectsConflict(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	p.Intraday = true
	d, e := parseBasketResearchDeclaration(raw)
	if e != nil {
		t.Fatal(e)
	}
	at := stocks[0].Candles[0].Begin
	c := rootCalendar(t, at, 8)
	d.Calendar = c.Artifact()
	raw, _ = json.Marshal(d)
	store, _ := basketRegistryStore(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	cache := precomputeDeclaredBasketSignals(store, raw, ind, stocks, p)
	if cache.InputError != "" || cache.Attempt == nil || cache.Attempt.State != "TESTED" {
		t.Fatal("calendar cache unavailable", cache.InputError, cache.Attempt)
	}
	p.Signals = cache
	r := runBasketRecordedExperiment(store, raw, ind, stocks, p)
	if r.Full.InputError != "" || r.Attempt == nil || r.Attempt.State != "TESTED" || r.SessionCalendar == nil || r.SessionCalendar.CalendarID != c.ID() || r.SessionCalendar.LiveAuthorized {
		t.Fatal("calendar profile rejected or overclaimed", r.Full.InputError, r.SessionCalendar)
	}
	i, _ := store.Inspect(r.Attempt.ID)
	parameters, _ := store.Object(i.Inputs.Objects["parameters"])
	var captured map[string]interface{}
	json.Unmarshal(parameters, &captured)
	if captured["RequireSessionCalendar"] != true || captured["SessionCalendar"] == nil {
		t.Fatal("calendar absent from bound parameters")
	}
	p.SessionCalendar = rootCalendar(t, at, 4)
	bad := runBasketRecordedExperiment(store, raw, ind, stocks, p)
	if bad.Full.InputError == "" || bad.Dates != 0 || bad.Attempt == nil || !bad.Attempt.Recorded || bad.Attempt.State == "TESTED" {
		t.Fatal("conflicting calendar was accepted", bad.Full.InputError, bad.Attempt)
	}
}
