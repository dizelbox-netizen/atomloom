package aistrat

import (
	"sync"
	"testing"
	"time"
)

func TestAITradeInputsPreserveOriginalRecommendationAcrossUpdates(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: 0, Total: 20}}, .7)
	sandboxTestBind(t, s)
	record, c = sandboxFreshRecord(record, c)
	s.recommendObserved(record, c.ObservedAt, c)
	first, err := s.ReadTradeInputs("SBER", nil)
	if err != nil || first.Observation == nil {
		t.Fatal(err)
	}
	original := first.Observation
	s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: 5, Total: 10}}, .7)
	s.mdl.mu.Lock()
	s.mdl.buyBase = -10
	s.mdl.sellBase = 10
	s.mdl.generation++
	s.mdl.mu.Unlock()
	nextCoverage := c
	nextCoverage.ObservedAt = c.ObservedAt.Add(time.Second)
	s.recommendObserved(record, nextCoverage.ObservedAt, nextCoverage)
	in, err := s.ReadTradeInputs("SBER", original)
	if err != nil || in.Recommendation.Action != "BUY" || in.Observation.ID() != original.ID() || !in.AccuracyPresent || in.Accuracy.Total != 20 || in.Accuracy.Acc() != 0 {
		t.Fatal("original recommendation or observed zero-hit counter lost", err)
	}
	in.Recommendation.TargetPrice = 999
	next, err := s.ReadTradeInputs("SBER", original)
	if err != nil || next.Recommendation.TargetPrice == 999 {
		t.Fatal("caller mutated original recommendation", err)
	}
	current, err := s.ReadResearchInputs("SBER", nil)
	if err != nil || current.Recommendation.Action == "BUY" {
		t.Fatal("control did not observe replacement", err)
	}
	frozen, err := s.ReadTradeInputs("SBER", nil)
	if err != nil || frozen.Recommendation.Action != "BUY" || frozen.Accuracy.Total != 20 {
		t.Fatal("research replacement changed admitted generation", err)
	}
}

func TestAITradeInputsRejectInvalidAccuracyAndRecommendationClocks(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	r := s.recommendObserved(record, c.ObservedAt, c)
	if !RecommendationFreshAt(r, s.cfg, c.ObservedAt) {
		t.Fatal("fresh recommendation refused")
	}
	for _, at := range []time.Time{r.Time.Add(-time.Nanosecond), r.BarBegin.Add(10 * time.Minute)} {
		if RecommendationFreshAt(r, s.cfg, at) {
			t.Fatal("future or expired recommendation accepted")
		}
	}
	copy := *r
	copy.DataAvailableAt = time.Time{}
	if RecommendationFreshAt(&copy, s.cfg, c.ObservedAt) {
		t.Fatal("unclocked recommendation accepted")
	}
	s.accStore.mu.Lock()
	s.accStore.stats["SBER"] = TickerAccStat{Hits: 21, Total: 20}
	s.accStore.mu.Unlock()
	if _, err := s.ReadResearchInputs("SBER", nil); err == nil {
		t.Fatal("invalid accuracy observation accepted")
	}
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("invalid accuracy entered candidate parameters")
	}
}

func TestAITradeInputsAtomicReadsAndAbsentRecommendation(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	sandboxTestBind(t, s)
	record, c = sandboxFreshRecord(record, c)
	s.recommendObserved(record, c.ObservedAt, c)
	if in, err := s.ReadResearchInputs("NONE", nil); err != nil || in.Recommendation != nil || in.AccuracyPresent {
		t.Fatal("absence not explicit", err)
	}
	if _, err := s.ReadTradeInputs("NONE", nil); err == nil {
		t.Fatal("unselected ticker allowed in trading inputs")
	}
	var wg sync.WaitGroup
	for role := 0; role < 3; role++ {
		wg.Add(1)
		go func(role int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if role == 0 {
					s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: i % 2, Total: 1}}, .7)
					continue
				}
				in, err := s.ReadTradeInputs("SBER", nil)
				if err != nil || in.Recommendation == nil || in.Observation == nil || in.Accuracy.Hits > in.Accuracy.Total {
					t.Error("torn auxiliary read", err)
					return
				}
			}
		}(role)
	}
	wg.Wait()
}
