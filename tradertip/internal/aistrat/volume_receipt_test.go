package aistrat

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecommendationVolumeReceiptRetainedAndValidatedInModelReplay(t *testing.T) {
	s, record, coverage := recommendationObservationFixture(t)
	id := strings.Repeat("a", 64)
	r := s.recommendObservedWithVolumeReceipt(record, coverage.ObservedAt, coverage, id)
	_, observation, err := s.RecommendationByTickerObserved(record.Ticker)
	if err != nil || observation == nil {
		t.Fatal(err)
	}
	parsed, err := ParseRecommendationObservation([]byte(observation.ArtifactText()), []byte(observation.ModelArtifactText()))
	if err != nil || r.SourceVolumeReceiptID != id || parsed.Recommendation().SourceVolumeReceiptID != id {
		t.Fatal("consumed model observation lost source identity", err)
	}
	var doc recommendationObservationDocument
	json.Unmarshal([]byte(observation.ArtifactText()), &doc)
	doc.Recommendation.SourceVolumeReceiptID = "malformed"
	raw, _ := json.Marshal(doc)
	if _, err := ParseRecommendationObservation(raw, []byte(observation.ModelArtifactText())); err == nil {
		t.Fatal("malformed source identity admitted")
	}
	hold := s.InvalidateObservationWithVolumeReceipt(record.Ticker, coverage.ObservedAt, id)
	if hold.Action != "HOLD" || !hold.DataAvailableAt.IsZero() || hold.SourceVolumeReceiptID != id {
		t.Fatal("HOLD lost rejected source identity", hold)
	}
	if r := s.ProcessCandlesWithVolumeReceiptAt(record.Ticker, nil, 1, coverage.ObservedAt, "bad"); r.Action != "HOLD" || r.SourceVolumeReceiptID != "" {
		t.Fatal("invalid provenance reached feature processing", r)
	}
}
