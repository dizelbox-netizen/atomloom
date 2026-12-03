package aistrat

import (
	"context"
	"time"
)

type DailyResearchStatus struct {
	RelabelCompletedFiles         int         `json:"relabel_completed_files"`
	RelabelTotalFiles             int         `json:"relabel_total_files,omitempty"`
	RelabelStageID                string      `json:"relabel_stage_id,omitempty"`
	RelabelCompletedDays          int         `json:"relabel_completed_days"`
	RelabelTotalDays              int         `json:"relabel_total_days,omitempty"`
	CalibrationPublished          string      `json:"calibration_published,omitempty"`
	ReviewDecisionID              string      `json:"review_decision_id,omitempty"`
	ReviewHistoryVerified         bool        `json:"review_history_verified"`
	ReviewOriginalSuccessInferred bool        `json:"review_original_success_inferred"`
	SandboxCandidateID            string      `json:"sandbox_candidate_id,omitempty"`
	SandboxParametersID           string      `json:"sandbox_parameters_id,omitempty"`
	InputCheckpointState          string      `json:"input_checkpoint_state,omitempty"`
	InputCheckpointSHA256         string      `json:"input_checkpoint_sha256,omitempty"`
	InputCheckpointReads          int         `json:"input_checkpoint_reads"`
	InputCheckpointChainVerified  bool        `json:"input_checkpoint_chain_verified"`
	Mode                          string      `json:"mode,omitempty"`
	InputsSHA256                  string      `json:"input_receipt_sha256,omitempty"`
	InputsComplete                bool        `json:"input_receipt_complete"`
	BlockedByDay                  string      `json:"blocked_by_day,omitempty"`
	Schema                        string      `json:"schema"`
	ReadOnly                      bool        `json:"read_only"`
	Scope                         string      `json:"scope"`
	Day                           string      `json:"day"`
	State                         string      `json:"state"`
	Issue                         string      `json:"issue,omitempty"`
	ResourceLimits                *WorkLimits `json:"resource_limits,omitempty"`
	ResourceUsage                 *WorkUsage  `json:"resource_usage,omitempty"`
	Events                        int         `json:"events"`
	Attempt                       string      `json:"attempt,omitempty"`
	EventSHA256                   string      `json:"event_sha256,omitempty"`
	ConfigSHA256                  string      `json:"config_sha256,omitempty"`
	SourceSHA256                  string      `json:"source_sha256,omitempty"`
	NamedBinarySHA256             string      `json:"named_binary_sha256,omitempty"`
	At                            time.Time   `json:"at"`
	HistoryVerified               bool        `json:"history_verified"`
	WorkerLivenessAttested        bool        `json:"worker_liveness_attested"`
	RuntimeImageAttested          bool        `json:"runtime_image_attested"`
	ExecutionAuthorized           bool        `json:"execution_authorized"`
	LiveApproved                  bool        `json:"live_approved"`
}

// Reads only a bounded latest journal view and its declared checkpoint head.
// No event-chain/input scans, raw/model reads, process inference or retry.
func (s *AIStrategy) DailyResearchStatus(ctx context.Context, day time.Time) DailyResearchStatus {
	v := DailyResearchStatus{Schema: "daily-research-evidence-v1", ReadOnly: true, Scope: "DAILY_WORKFLOW_ONLY", State: "unavailable"}
	if s == nil || ctx == nil || day.IsZero() {
		v.Issue = "invalid_status_request"
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	v.Day = forecastDate(day).Format("2006-01-02")
	barrier, err := readDailyBarrier(ctx, s.cfg)
	if err != nil {
		v.Issue = "journal_unavailable"
		return v
	}
	if barrier != nil && barrier.State == "review" {
		v.setMode(barrier.Mode)
		v.State, v.Issue = "review_required", barrier.Issue
		v.BlockedByDay = barrier.Day
		v.checkpointFromBarrier(ctx, s.cfg, barrier)
		return v
	}
	if barrier != nil && (barrier.State == "active" || barrier.State == "checking") && barrier.Day != v.Day {
		v.setMode(barrier.Mode)
		v.State, v.Issue = "unresolved", "earlier_daily_attempt_unresolved"
		v.BlockedByDay = barrier.Day
		v.checkpointFromBarrier(ctx, s.cfg, barrier)
		return v
	}
	view, err := readDailyJob(ctx, s.cfg, day, false)
	if err != nil {
		v.Issue = "journal_unavailable"
		return v
	}
	v.State = "not_started"
	if view == nil || view.last == nil {
		return v
	}
	v.Events, v.EventSHA256, v.Attempt, v.At = view.head.Count, view.head.Last, view.last.Attempt, view.last.At
	v.setMode(view.start.Start.Mode)
	v.checkpointMetadata(ctx, s.cfg, day, view)
	v.ConfigSHA256, v.SourceSHA256, v.NamedBinarySHA256 = view.start.Start.ConfigSHA256, view.start.Start.Source.id(), view.start.Start.NamedBinarySHA256
	switch view.last.Kind {
	case "review":
		v.State, v.Issue = "review_required", view.last.Issue
	case "start":
		v.State, v.Issue = "unresolved", "terminal_not_recorded"
	case "terminal":
		v.State, v.Issue = view.last.End.Status, view.last.End.Issue
		if view.last.End.Status == "deferred" && view.last.End.Issue == "resource_deferred" {
			limits, usage := view.start.Start.Limits, view.last.End.Usage
			v.ResourceLimits, v.ResourceUsage = &limits, &usage
		}
		v.CalibrationPublished = view.last.End.CalibrationPublished
		v.RelabelStageID, v.RelabelCompletedDays, v.RelabelTotalDays = view.last.End.RelabelStageID, view.last.End.RelabelCompletedDays, view.last.End.RelabelTotalDays
		v.RelabelCompletedFiles, v.RelabelTotalFiles = view.last.End.RelabelCompletedFiles, view.last.End.RelabelTotalFiles
		v.InputsSHA256, v.InputsComplete = view.last.End.InputsSHA256, view.last.End.InputsComplete
		v.SandboxCandidateID, v.SandboxParametersID = view.last.End.SandboxCandidateID, view.last.End.SandboxParametersID
	}
	// Declared bounded review metadata only, without scanning its whole chain,
	// input copies, raw history or models. Never turn abandonment into success.
	if barrier != nil && barrier.State == "reviewed" && barrier.Day == v.Day {
		d, err := readResearchReviewDecision(ctx, s.cfg, barrier.ReviewID)
		if err != nil || d.Sequence != barrier.ReviewSequence || d.Proposal.DayHead != view.head {
			v.State, v.Issue = "unavailable", "review_metadata_unavailable"
			return v
		}
		v.State, v.Issue, v.ReviewDecisionID = "abandoned", "", barrier.ReviewID
	} else if view.start.Start.ReviewID != "" {
		v.ReviewDecisionID = view.start.Start.ReviewID
	}
	return v
}

// Declared bounded metadata only. The status never scans checkpoint events,
// archived input objects or raw/model history, and never asserts integrity.
func (v *DailyResearchStatus) checkpointFromBarrier(ctx context.Context, cfg Config, barrier *dailyJobBarrier) {
	day, err := time.ParseInLocation("2006-01-02", barrier.Day, mskZone)
	if err != nil {
		return
	}
	view, err := readDailyJob(ctx, cfg, day, false)
	if err == nil && view != nil && view.start != nil && view.start.Attempt == barrier.Attempt {
		v.checkpointMetadata(ctx, cfg, day, view)
	}
}
func (v *DailyResearchStatus) checkpointMetadata(ctx context.Context, cfg Config, day time.Time, view *dailyJobView) {
	if view.start.Start.InputCheckpointVersion != 1 {
		return
	}
	v.InputCheckpointState = "unavailable"
	h, id, err := researchCheckpointHeadContext(ctx, cfg, day, view.start.Attempt, dailyEventID(view.start))
	if err != nil {
		return
	}
	if view.last.Kind == "terminal" && (id != view.last.End.InputCheckpointSHA256 || h.Receipt != view.last.End.InputsSHA256) {
		return
	}
	v.InputCheckpointSHA256, v.InputCheckpointReads = id, h.Reads
	v.InputCheckpointState = "declared_open"
	if h.Receipt != "" {
		v.InputCheckpointState = "declared_sealed"
	}
}

func (v *DailyResearchStatus) setMode(mode string) {
	v.Mode = mode
	if workerResearchMode(mode) {
		v.Scope = "PUBLIC_WORKER_INVOCATION_ONLY"
	}
}
