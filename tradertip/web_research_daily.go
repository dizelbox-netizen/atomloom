package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// Daily observations are presentation evidence, never an execution permission.
// Pointers distinguish explicit false/zero from absent or null evidence.
type researchDailyObservation struct {
	Schema                  string         `json:"schema"`
	AsOf                    string         `json:"asOf"`
	JobStatus               string         `json:"jobStatus"`
	CollectionStatus        string         `json:"collectionStatus"`
	Requested               *bool          `json:"requested"`
	ExpectedJobs            *int           `json:"expectedJobs"`
	ObservedJobs            *int           `json:"observedJobs"`
	UnavailableJobs         *int           `json:"unavailableJobs"`
	FailedJobs              *int           `json:"failedJobs"`
	PendingJobs             *int           `json:"pendingJobs"`
	Rows                    *int           `json:"rows"`
	Statuses                map[string]int `json:"statuses"`
	ObservedAt              *time.Time     `json:"observedAt"`
	ReportSHA256            string         `json:"reportSHA256"`
	ProjectedLegacyReport   *bool          `json:"projectedLegacyReport"`
	SessionCoverageAttested *bool          `json:"sessionCoverageAttested"`
	MicrostructureAvailable *bool          `json:"microstructureAvailable"`
	TrainingEligible        *bool          `json:"trainingEligible"`
	ExecutionAuthorized     *bool          `json:"executionAuthorized"`
	ValidatedOOS            *bool          `json:"validatedOOS"`
	LiveApproved            *bool          `json:"liveApproved"`
}

func (v *researchDailyObservation) UnmarshalJSON(raw []byte) error {
	type plain researchDailyObservation
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	required := []string{"schema", "asOf", "jobStatus", "collectionStatus", "requested", "expectedJobs", "observedJobs", "unavailableJobs", "failedJobs", "pendingJobs", "rows", "statuses", "observedAt", "reportSHA256", "projectedLegacyReport", "sessionCoverageAttested", "microstructureAvailable", "trainingEligible", "executionAuthorized", "validatedOOS", "liveApproved"}
	if len(fields) != len(required) {
		return fmt.Errorf("incomplete daily observation")
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return fmt.Errorf("missing daily observation field")
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*plain)(v))
}

func validateResearchDailyObservation(v *researchDailyObservation, now time.Time) error {
	if v == nil { // Legacy exports remain readable; availability stays unknown.
		return nil
	}
	invalid := func() error { return fmt.Errorf("invalid daily observation evidence") }
	if v.Schema != "daily-observation-view-v1" || (v.JobStatus != "COMPLETE" && v.JobStatus != "COMPLETE_WITH_DATA_GAPS") || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(v.ReportSHA256) || v.Requested == nil || v.ProjectedLegacyReport == nil || v.Statuses == nil {
		return invalid()
	}
	for _, flag := range []*bool{v.SessionCoverageAttested, v.MicrostructureAvailable, v.TrainingEligible, v.ExecutionAuthorized, v.ValidatedOOS, v.LiveApproved} {
		if flag == nil || *flag {
			return invalid()
		}
	}
	day, err := time.Parse("2006-01-02", v.AsOf)
	if err != nil || !day.Before(time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)) {
		return invalid()
	}
	for _, n := range []*int{v.ExpectedJobs, v.ObservedJobs, v.UnavailableJobs, v.FailedJobs, v.PendingJobs, v.Rows} {
		if n == nil || *n < 0 || *n > 1<<30 {
			return invalid()
		}
	}
	total, pending := 0, 0
	for state, n := range v.Statuses {
		if n < 1 || n > 3 {
			return invalid()
		}
		switch state {
		case "CAPTURED", "DATA_UNAVAILABLE", "FAILED":
		case "QUEUED", "STARTED", "INTERRUPTED":
			pending += n
		default:
			return invalid()
		}
		total += n
	}
	expected, status := 0, "NOT_REQUESTED"
	if *v.Requested {
		expected = 3
		status = "INCOMPLETE"
		if v.Statuses["CAPTURED"] == 3 {
			status = "OBSERVED"
		} else if v.Statuses["CAPTURED"] > 0 {
			status = "PARTIAL"
		} else if v.Statuses["DATA_UNAVAILABLE"] == 3 {
			status = "UNAVAILABLE"
		}
	}
	if total != expected || *v.ExpectedJobs != expected || *v.ObservedJobs != v.Statuses["CAPTURED"] || *v.UnavailableJobs != v.Statuses["DATA_UNAVAILABLE"] || *v.FailedJobs != v.Statuses["FAILED"] || *v.PendingJobs != pending || v.CollectionStatus != status || ((*v.Rows > 0) != (*v.ObservedJobs > 0)) {
		return invalid()
	}
	if *v.Requested && status != "OBSERVED" && v.JobStatus == "COMPLETE" && !*v.ProjectedLegacyReport {
		return invalid()
	}
	if (v.ObservedAt == nil && *v.ObservedJobs > 0) || (v.ObservedAt != nil && (v.ObservedAt.IsZero() || v.ObservedAt.After(now.Add(time.Minute)))) {
		return invalid()
	}
	return nil
}

// This is the collection schedule, not an assertion about MOEX trading days.
func researchDailyFreshness(v *researchDailyObservation, now time.Time) (*bool, string) {
	moscow := now.In(time.FixedZone("MSK", 3*60*60))
	days := -1
	if moscow.Hour()*60+moscow.Minute() < 9*60+10 {
		days = -2
	}
	expected := moscow.AddDate(0, 0, days).Format("2006-01-02")
	if v == nil {
		return nil, expected
	}
	stale := v.Requested == nil || !*v.Requested || v.AsOf < expected
	return &stale, expected
}
