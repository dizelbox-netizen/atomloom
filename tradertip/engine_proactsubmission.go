package main

import (
	"log"
	"time"
	"tradertip/internal/risk"
)

// recordProactivePlacement records an admitted placement, not an executed fill.
func (e *Engine) recordProactivePlacement(a Action, placementErr error, at time.Time) {
	// Rejection and uncertain execution are not evidence of an admitted entry.
	// Existing accounting reconciliation remains responsible for uncertainty.
	if placementErr != nil {
		return
	}
	if e.cfg.Proactive != nil {
		e.cfg.Proactive.RecordOriginalAdmission(at.In(risk.MSK).Format("2006-01-02"), a.Ticker, a.ProactExit, a.ProactMul > 0)
		if a.ProactMul <= 0 {
			return
		}
		if a.ProactBranch != "" {
			log.Printf("[план-дня] вход %s через ветку %s (множитель размера ×%.0f%%)", a.Ticker, a.ProactBranch, a.ProactMul*100)
		} else {
			log.Printf("[план-дня] вход %s вне веток плана — мягкий режим, множитель ×%.0f%%", a.Ticker, a.ProactMul*100)
		}
	}
}
