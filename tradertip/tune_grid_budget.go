package main

import (
	"fmt"
	"sync"
	"time"
)

type gridBudgetSpec struct {
	DevelopmentLimit int `json:"developmentLimit"`
	ValidationLimit  int `json:"validationLimit"`
	MaxSeconds       int `json:"maxSeconds"`
}
type gridSearchBudget struct {
	mu             sync.Mutex
	spec           gridBudgetSpec
	started        time.Time
	used           int
	validationUsed bool
}

func newGridSearchBudget(maxRuns, maxMinutes int) (*gridSearchBudget, error) {
	if maxRuns < 2 || maxMinutes <= 0 {
		return nil, fmt.Errorf("positive grid budget with reserved validation run required")
	}
	return &gridSearchBudget{spec: gridBudgetSpec{DevelopmentLimit: maxRuns - 1, ValidationLimit: 1, MaxSeconds: maxMinutes * 60}, started: time.Now()}, nil
}
func (b *gridSearchBudget) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used >= b.spec.DevelopmentLimit || time.Since(b.started) >= time.Duration(b.spec.MaxSeconds)*time.Second {
		return false
	}
	b.used++
	return true
}
func (b *gridSearchBudget) available() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used < b.spec.DevelopmentLimit && time.Since(b.started) < time.Duration(b.spec.MaxSeconds)*time.Second
}
func (b *gridSearchBudget) count() int { b.mu.Lock(); defer b.mu.Unlock(); return b.used }

// The deadline limits admission, not the duration of an already running replay.
// Reservation happens in the producer so worker scheduling cannot choose which
// configurations fit into the declared development budget.
func (b *gridSearchBudget) takeValidation() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.validationUsed || time.Since(b.started) >= time.Duration(b.spec.MaxSeconds)*time.Second {
		return false
	}
	b.validationUsed = true
	return true
}
