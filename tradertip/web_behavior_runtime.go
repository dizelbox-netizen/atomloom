package main

import (
	"encoding/json"
	"net/http"
	"time"
	"tradertip/internal/behavior"
)

func (d *dashboard) apiBehaviorRuntimeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "используйте GET", http.StatusMethodNotAllowed)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var source *behavior.SourceEvidence
	var plannedOpen *time.Time
	if d.behStartup != nil {
		value := d.behStartup.Evidence()
		source = &value
	}
	if d.eng == nil && source == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false, "status": "UNAVAILABLE"})
		return
	}
	at := time.Now()
	records := []behaviorRuntime{}
	required := false
	if d.eng != nil {
		records = d.eng.behaviorRuntimeAt(at)
		if opening := d.eng.sessionSchedule.plannedBehaviorOpen(at); !opening.IsZero() {
			plannedOpen = &opening
		}
		d.eng.mu.Lock()
		required = len(d.eng.behCovered) > 0
		d.eng.mu.Unlock()
	}
	_ = json.NewEncoder(w).Encode(struct {
		Enabled                 bool                     `json:"enabled"`
		Status                  string                   `json:"status"`
		ExecutionAuthorized     bool                     `json:"executionAuthorized"`
		ResearchReleaseRequired bool                     `json:"researchReleaseRequired"`
		ObservedAt              time.Time                `json:"observedAt"`
		PlannedOpenAt           *time.Time               `json:"plannedOpenAt,omitempty"`
		Records                 []behaviorRuntime        `json:"records"`
		Source                  *behavior.SourceEvidence `json:"source,omitempty"`
		EngineAvailable         bool                     `json:"engineAvailable"`
		Observation             *componentActivity       `json:"observation,omitempty"`
	}{Enabled: len(records) > 0, Status: "RESEARCH_ONLY", ResearchReleaseRequired: required, ObservedAt: at.UTC(), PlannedOpenAt: plannedOpen, Records: records, Source: source, EngineAvailable: d.eng != nil, Observation: d.sandboxObservers.activity("behavior")})
}
