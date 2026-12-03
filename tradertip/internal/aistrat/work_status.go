package aistrat

import (
	"context"
	"time"
)

type WorkStatus struct {
	Schema           string                `json:"schema"`
	ReadOnly         bool                  `json:"readOnly"`
	State            string                `json:"state"`
	Issue            string                `json:"issue,omitempty"`
	LocalRunning     bool                  `json:"localRunning"`
	Limits           WorkLimits            `json:"limits"`
	Usage            WorkUsage             `json:"usage"`
	LastPhase        string                `json:"lastPhase,omitempty"`
	LastError        string                `json:"lastError,omitempty"`
	ResourceDeferred bool                  `json:"resourceDeferred"`
	RemainingDays    int                   `json:"remainingDays"`
	ForecastPending  bool                  `json:"forecastPending"`
	ForecastReview   *ForecastUpdateReview `json:"forecastReview,omitempty"`
	ShapesPending    bool                  `json:"shapesPending"`
	UpdatedAt        time.Time             `json:"updatedAt"`
	CapturedAt       time.Time             `json:"capturedAt"`
}

// Reads only a bounded progress receipt. It does not scan market/model data,
// start a job, infer an external worker's liveness or authorize trading.
func (s *AIStrategy) CatchUpWorkStatus(ctx context.Context) WorkStatus {
	v := WorkStatus{Schema: "ai-work-status-v1", ReadOnly: true, State: "unavailable", CapturedAt: time.Now().UTC()}
	if ctx == nil {
		v.Issue = "context_required"
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	limits, err := s.cfg.CatchUpWork.normalized()
	if err != nil {
		v.Issue = "invalid_limits"
		return v
	}
	v.Limits = limits
	if s.catchUpMu.TryLock() {
		s.catchUpMu.Unlock()
	} else {
		v.LocalRunning = true
	}
	p, err := loadCatchUpProgress(ctx, s.cfg)
	if err != nil {
		v.Issue = "progress_unavailable"
		return v
	}
	if p == nil {
		v.State = "not_started"
		if v.LocalRunning {
			v.State = "running"
		}
		return v
	}
	v.Usage, v.LastPhase, v.LastError, v.ResourceDeferred, v.RemainingDays = p.Usage, p.LastPhase, p.LastError, p.ResourceDeferred, p.RemainingDays
	v.ForecastPending, v.ShapesPending, v.UpdatedAt = p.ForecastPending, p.ShapesPending, p.UpdatedAt
	if !p.ForecastPending {
		review, err := readForecastUpdateReview(ctx, s.cfg)
		if err != nil {
			v.Issue = "forecast_review_unavailable"
		} else if review.matches(p.ForecastInputID, p.ForecastStoreID) {
			v.ForecastReview = review
		}
	}
	switch {
	case v.LocalRunning:
		v.State = "running"
	case p.ResourceDeferred:
		v.State = "deferred"
	case p.LastError != "":
		v.State = "interrupted"
	case p.ForecastPending || p.ShapesPending || p.RemainingDays > 0:
		v.State = "pending"
	default:
		v.State = "acknowledged"
	}
	return v
}
