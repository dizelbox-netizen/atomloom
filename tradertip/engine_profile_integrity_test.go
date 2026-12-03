package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"tradertip/internal/executionprofile"
)

func TestCandidateProfileIntegrityBusyAdaptiveSurvivesInspection(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	healthy := mustCandidate(t, e)
	a.mu.Lock()
	busy, err := e.captureCandidateProfile()
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	a.mu.Unlock()
	if err != nil || busy == nil {
		t.Fatal("busy adaptive state must remain an inspectable negative result", err)
	}
	part := candidatePart(t, busy, "adaptive")
	if part.State != "UNAVAILABLE" || part.Issue != "snapshot_busy" || part.ID != "" || busy.Info().ID == healthy.Info().ID {
		t.Fatal("busy capture hid the failure or reused previous state", part)
	}
	parsed, err := executionprofile.Parse(busy.Artifact())
	if err != nil || parsed == nil || !reflect.DeepEqual(busy.Info(), parsed.Info()) {
		t.Fatal("actual engine failure cannot pass independent profile inspection", err)
	}
	var response candidateProfileResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ID != busy.Info().ID || response.ExecutionAuthorized || response.FullProfileReady {
		t.Fatal("API disagrees with the captured unavailable profile", w.Code)
	}
	if b.buys+b.sells+b.cancels != 0 {
		t.Fatal("negative profile inspection touched trading")
	}
}
