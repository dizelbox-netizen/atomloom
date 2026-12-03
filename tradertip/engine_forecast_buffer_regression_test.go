package main

import (
	"strings"
	"testing"
	"time"
)

func TestForecastBufferOwnedPositionsDoNotChangeThroughCaller(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", .8, 12*60, 15*60), atMin(10, 0))
	positions := map[string]int{"SBER": 10}
	b.setHeld(positions)
	delete(positions, "SBER")
	if _, _, _, ok := b.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatal("caller mutation erased held position and enabled duplicate entry")
	}
}
func TestForecastBufferOlderResultCannotOverwriteFreshPlan(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", .8, 14*60, 15*60), atMin(11, 0))
	b.feedPlan("SBER", fcPlan("BUY", .3, 13*60, 15*60), atMin(10, 0))
	if task := b.tasks["SBER"]; task == nil || task.Score != .8 || !task.Created.Equal(atMin(11, 0)) || !b.lastFeed["SBER"].Equal(atMin(11, 0)) {
		t.Fatal("older result replaced later request", task)
	}
}
func TestForecastBufferRefusedPlanCannotOfferEntry(t *testing.T) {
	b := newForecastBuffer()
	plan := fcPlan("BUY", .8, 12*60, 15*60)
	plan.Issue = "forecast_inputs_after_request"
	b.feedPlan("SBER", plan, atMin(10, 0))
	if _, _, _, ok := b.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatal("explicitly unavailable forecast created an entry")
	}
}
func TestForecastBufferTaskCannotBeUsedBeforeCreation(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", .8, 12*60, 15*60), atMin(10, 0))
	b.tasks["SBER"].Created = atMin(13, 0)
	if _, _, _, ok := b.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatal("task from future creation time was offered in the past")
	}
}
func TestForecastBufferUIHonorsOriginalAI2Expiry(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlanSrc("SBER", fcPlan("BUY", .8, 12*60, 15*60), atMin(10, 0), "ai2")
	b.tasks["SBER"].ValidUntil = atMin(12, 10)
	b.tasks["SBER"].ai2Authority = func(time.Time) bool { return true }
	if _, _, _, ok := b.offerEntry("SBER", atMin(12, 11)); ok {
		t.Fatal("expiry positive control")
	}
	rows := b.snapshot(atMin(12, 11))
	if len(rows) != 1 || rows[0].Observing || !strings.Contains(rows[0].Status, "истёк срок прогноза") {
		t.Fatal("UI presents expired forecast as observing", rows)
	}
}
func TestForecastBufferProfileHasFullDetachedState(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", .8, 12*60, 15*60), atMin(10, 0))
	e.SetForecastBuffer(b)
	source, err := e.captureCandidateProfileAt(atMin(12, 0))
	if err != nil {
		t.Fatal(err)
	}
	if part := candidatePart(t, source, "forecastBuffer"); part.State != "CAPTURED" || part.ID == "" {
		t.Fatal("forecast queue has no runtime adapter", part)
	}
}
