package aistrat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// ErrShapeRefreshPending means the startup worker can resume with a fresh budget.
var ErrShapeRefreshPending = fmt.Errorf("startup shape history has more work: %w", ErrWorkBudget)

type startupShapeRefresh struct {
	historicalReadBatch
	input shapeHistoryRead
}

func (s *AIStrategy) refreshStartupShapesContext(ctx context.Context, at time.Time) error {
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return err
	}
	if !s.shapeRefreshMu.TryLock() {
		return ErrShapeRefreshBusy
	}
	defer s.shapeRefreshMu.Unlock()
	window, err := shapeHistoryWindow(s.cfg.Shape.Days)
	if err != nil {
		return err
	}
	report, err := historicalInputWindow(s.cfg.AnalysisIntervalMin, forecastDate(at).AddDate(0, 0, -window), at)
	if err != nil {
		return err
	}
	stage := s.startupShapes
	if stage == nil || !stage.report.Before.Equal(report.Before) || !stage.report.From.Equal(report.From) {
		stage = &startupShapeRefresh{historicalReadBatch: historicalReadBatch{report: report}}
		s.startupShapes = stage
	}
	root := filepath.Join(s.cfg.BaseDir(), "raw")
	before := stage.progress()
	err = stage.advance(ctx, root, stage.input.add)
	if err == nil {
		stage.input.report = stage.report
		stage.input.finish()
		err = s.fitShapeHistoryContext(ctx, root, stage.input, stage.verify)
	}
	err = stage.continueAfter(err, before)
	if errors.Is(err, ErrHistoricalReadPending) {
		return fmt.Errorf("%w (%d files parsed, %d verified)", ErrShapeRefreshPending, len(stage.report.Files), len(stage.verified))
	}
	s.startupShapes = nil
	return err
}
