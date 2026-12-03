package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/strictjson"
)

type researchEventDrawdown struct {
	Schema              string `json:"schema"`
	Status              string `json:"status"`
	ObservationJSON     string `json:"observationJSON"`
	ObservationSHA256   string `json:"observationSHA256"`
	VerificationSHA256  string `json:"verificationSHA256"`
	ArtifactSHA256      string `json:"artifactSHA256"`
	CodeID              string `json:"codeID"`
	DataID              string `json:"dataID"`
	ValidatedOOS        *bool  `json:"validatedOOS"`
	ExecutionAuthorized *bool  `json:"executionAuthorized"`
	LiveApproved        *bool  `json:"liveApproved"`
}

type researchDrawdownObservation struct {
	Schema          string          `json:"schema"`
	TimeZone        string          `json:"time_zone"`
	Observations    int             `json:"observations"`
	Scope           string          `json:"scope"`
	Durations       string          `json:"durations"`
	MaxDrawdown     *float64        `json:"max_drawdown"`
	WorstEpisode    json.RawMessage `json:"worst_episode"`
	FirstMarkAt     *time.Time      `json:"first_mark_at"`
	LastMarkAt      *time.Time      `json:"last_mark_at"`
	UnderwaterAtEnd *bool           `json:"underwater_at_end"`
	CurrentPeakAt   *time.Time      `json:"current_episode_peak_at"`
	CurrentSeconds  *float64        `json:"current_underwater_seconds"`
	LongestSeconds  *float64        `json:"longest_underwater_seconds"`
}

type researchDrawdownEpisode struct {
	PeakAt           *time.Time `json:"peak_at"`
	TroughAt         *time.Time `json:"trough_at"`
	PeakMark         *int       `json:"peak_mark"`
	TroughMark       *int       `json:"trough_mark"`
	PeakEquity       *float64   `json:"peak_equity"`
	TroughEquity     *float64   `json:"trough_equity"`
	PeakToTrough     *float64   `json:"peak_to_trough_seconds"`
	RecoveredAt      *time.Time `json:"recovered_at"`
	RecoveryMark     *int       `json:"recovery_mark"`
	PeakToRecovery   *float64   `json:"peak_to_recovery_seconds"`
	TroughToRecovery *float64   `json:"trough_to_recovery_seconds"`
}

func decodeResearchDrawdown(raw []byte, value any, required ...string) error {
	var fields map[string]json.RawMessage
	if strictjson.Check(raw) != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != len(required) {
		return fmt.Errorf("invalid event drawdown object")
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return fmt.Errorf("missing event drawdown field")
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(value)
}

func validateResearchEventDrawdown(row researchExperiment) error {
	if len(row.EventDrawdown) == 0 {
		return nil
	}
	bad := fmt.Errorf("invalid event drawdown evidence")
	if len(row.EventDrawdown) > 16384 {
		return bad
	}
	var publication researchEventDrawdown
	if decodeResearchDrawdown(row.EventDrawdown, &publication, "schema", "status", "observationJSON", "observationSHA256", "verificationSHA256", "artifactSHA256", "codeID", "dataID", "validatedOOS", "executionAuthorized", "liveApproved") != nil {
		return bad
	}
	if publication.Schema != "research-event-drawdown-v1" ||
		!archiveFalse(publication.ValidatedOOS) || !archiveFalse(publication.ExecutionAuthorized) || !archiveFalse(publication.LiveApproved) ||
		!validResearchHash(publication.ArtifactSHA256) || publication.ArtifactSHA256 != row.ArtifactSHA256 ||
		!validResearchHash(publication.CodeID) || publication.CodeID != row.CodeID ||
		!validResearchHash(publication.DataID) || publication.DataID != row.DataID ||
		!validResearchHash(publication.ObservationSHA256) || len(publication.ObservationJSON) > 8192 ||
		qualityHash([]byte(publication.ObservationJSON)) != publication.ObservationSHA256 {
		return bad
	}
	switch publication.Status {
	case "ENGINE_RECORDED":
		if publication.VerificationSHA256 != "" {
			return bad
		}
	case "SOURCE_CHECK_BOUND":
		if !validResearchHash(publication.VerificationSHA256) {
			return bad
		}
	default:
		return bad
	}
	var observation researchDrawdownObservation
	if decodeResearchDrawdown([]byte(publication.ObservationJSON), &observation, "schema", "time_zone", "observations", "scope", "durations", "max_drawdown", "worst_episode", "first_mark_at", "last_mark_at", "underwater_at_end", "current_episode_peak_at", "current_underwater_seconds", "longest_underwater_seconds") != nil {
		return bad
	}
	finite := func(v *float64) bool { return v != nil && finiteResearchValue(*v) }
	if observation.Schema != "event-mark-drawdown-v1" || observation.TimeZone != "UTC" ||
		observation.Scope != "engine_recorded_marks_not_independently_reconstructed" || observation.Durations != "observed_clock_time_not_continuous_market_path" ||
		observation.Observations < 1 || observation.Observations > 1_000_000_000 ||
		!finite(observation.MaxDrawdown) || math.Abs(*observation.MaxDrawdown-row.Drawdown) > 1e-12 || *observation.MaxDrawdown < 0 || *observation.MaxDrawdown > 1 ||
		!finite(observation.CurrentSeconds) || !finite(observation.LongestSeconds) || *observation.CurrentSeconds < 0 || *observation.LongestSeconds < *observation.CurrentSeconds || observation.UnderwaterAtEnd == nil || len(row.Period) != 2 {
		return bad
	}
	msk := time.FixedZone("MSK", 3*3600)
	period := func(s string, end bool) (time.Time, error) {
		if t, err := time.ParseInLocation("2006-01-02", s, msk); err == nil {
			if end && !row.PeriodEndExclusive {
				t = t.AddDate(0, 0, 1)
			}
			return t, nil
		}
		return time.Parse(time.RFC3339Nano, s)
	}
	from, e1 := period(row.Period[0], false)
	until, e2 := period(row.Period[1], true)
	validTime := func(t *time.Time) bool {
		if t == nil || t.IsZero() {
			return false
		}
		_, offset := t.Zone()
		return offset == 0 && !t.Before(from) && !t.After(until)
	}
	if e1 != nil || e2 != nil || !until.After(from) || !validTime(observation.FirstMarkAt) || !validTime(observation.LastMarkAt) || observation.LastMarkAt.Before(*observation.FirstMarkAt) || observation.LastMarkAt.After(time.Now().Add(time.Minute)) || *observation.LongestSeconds > observation.LastMarkAt.Sub(*observation.FirstMarkAt).Seconds()+1e-6 {
		return bad
	}
	within := func(t *time.Time) bool {
		return validTime(t) && !t.Before(*observation.FirstMarkAt) && !t.After(*observation.LastMarkAt)
	}
	duration := func(value *float64, a, b *time.Time) bool {
		return finite(value) && *value >= 0 && math.Abs(*value-b.Sub(*a).Seconds()) <= 1e-6
	}
	if *observation.UnderwaterAtEnd {
		if !within(observation.CurrentPeakAt) || !duration(observation.CurrentSeconds, observation.CurrentPeakAt, observation.LastMarkAt) {
			return bad
		}
	} else if observation.CurrentPeakAt != nil || *observation.CurrentSeconds != 0 {
		return bad
	}
	if bytes.Equal(bytes.TrimSpace(observation.WorstEpisode), []byte("null")) {
		if *observation.MaxDrawdown != 0 || *observation.UnderwaterAtEnd || *observation.LongestSeconds != 0 {
			return bad
		}
		return nil
	}
	var episode researchDrawdownEpisode
	if decodeResearchDrawdown(observation.WorstEpisode, &episode, "peak_at", "trough_at", "peak_mark", "trough_mark", "peak_equity", "trough_equity", "peak_to_trough_seconds", "recovered_at", "recovery_mark", "peak_to_recovery_seconds", "trough_to_recovery_seconds") != nil {
		return bad
	}
	if *observation.MaxDrawdown <= 0 || !within(episode.PeakAt) || !within(episode.TroughAt) || episode.TroughAt.Before(*episode.PeakAt) ||
		episode.PeakMark == nil || episode.TroughMark == nil || *episode.PeakMark < 0 || *episode.TroughMark <= *episode.PeakMark || *episode.TroughMark > observation.Observations ||
		!finite(episode.PeakEquity) || !finite(episode.TroughEquity) || *episode.PeakEquity <= 0 || *episode.TroughEquity < 0 ||
		math.Abs(1 - *episode.TroughEquity / *episode.PeakEquity - *observation.MaxDrawdown) > 1e-12 || !duration(episode.PeakToTrough, episode.PeakAt, episode.TroughAt) {
		return bad
	}
	if episode.RecoveredAt == nil {
		if episode.RecoveryMark != nil || episode.PeakToRecovery != nil || episode.TroughToRecovery != nil || !*observation.UnderwaterAtEnd || !observation.CurrentPeakAt.Equal(*episode.PeakAt) {
			return bad
		}
	} else if !within(episode.RecoveredAt) || episode.RecoveredAt.Before(*episode.TroughAt) || episode.RecoveryMark == nil || *episode.RecoveryMark <= *episode.TroughMark || *episode.RecoveryMark > observation.Observations ||
		!duration(episode.PeakToRecovery, episode.PeakAt, episode.RecoveredAt) || !duration(episode.TroughToRecovery, episode.TroughAt, episode.RecoveredAt) || *episode.PeakToRecovery > *observation.LongestSeconds+1e-6 {
		return bad
	}
	return nil
}
