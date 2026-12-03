package main

import (
	"encoding/json"
	"net/http"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
)

const candidateProfileTTL = 30 * time.Second

type candidateProfileResponse struct {
	executionprofile.Info
	ObservedAt      time.Time                        `json:"observedAt,omitempty"`
	ValidUntil      time.Time                        `json:"validUntil,omitempty"`
	Definition      executionprofile.DefinitionInfo  `json:"definition"`
	Observation     executionprofile.ObservationInfo `json:"observation"`
	DefinitionIssue string                           `json:"definitionIssue,omitempty"`
	Selection       portfolioSelectionStatus         `json:"selection"`
	Portfolio       *portfolioRuntimeStatus          `json:"portfolio,omitempty"`
	Activity        map[string]componentActivity     `json:"activity,omitempty"`
}

// Metadata only. Embedded model/configuration artifacts and their internal
// fields are available to isolated research, never exposed by this HTTP route.
func (d *dashboard) apiCandidateProfileHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "используйте GET", http.StatusMethodNotAllowed)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	at := time.Now().UTC()
	eng := d.eng // Set before the dashboard starts serving.
	var profile *executionprofile.Snapshot
	var definition *executionprofile.Definition
	var observation *executionprofile.Observation
	issue := ""
	// Dashboard pipeline inputs must come from one owned read. Never wait
	// behind a refresh, and never reuse previous metadata on a failed read.
	if d.mu.TryRLock() {
		ind, _ := d.ind.(*strategy.Set)
		pipeline := portfolioPipeline(d.stocks, d.interval, d.history, d.buyBuf, d.sellBuf)
		d.mu.RUnlock()
		var err error
		profile, definition, observation, err = eng.captureExecutionObservation(ind, pipeline, at)
		if err != nil {
			issue = "definition_or_observation_unavailable"
		}
	} else {
		issue = "dashboard_inputs_busy"
	}
	selection, loaded := eng.observePortfolioProfile(d.tuneDataDir, definition, at)
	response := candidateProfileResponse{Info: profile.Info(), Definition: definition.Info(), Observation: observation.Info(), DefinitionIssue: issue,
		Selection: selection, Portfolio: loaded, Activity: d.componentActivities()}
	if profile != nil {
		response.ObservedAt = at
		response.ValidUntil = response.ObservedAt.Add(candidateProfileTTL)
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(response)
}
