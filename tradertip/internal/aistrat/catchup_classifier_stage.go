package aistrat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

type catchUpClassifierDay struct {
	date    time.Time
	files   []string
	next    int
	hasBars bool
}

// Labels live in the training object store, but the draft manifest is private
// to this process. The active head advances only with the normal transaction.
type catchUpClassifierStage struct {
	base, config             string
	through                  time.Time
	model                    *TradingModel
	generation               uint64
	worker                   *AIStrategy
	warmups                  catchUpWarmups
	files                    map[string]string
	inputs                   map[string]string
	verified                 map[string]relabelFileStamp
	days                     []catchUpClassifierDay
	completed, points, limit int
	extend                   bool
	candidate                *TradingModel
	fit                      *classifierFit
	fitInputID               string
}

func (stage *catchUpClassifierStage) fitCandidate(ctx context.Context, rows []LabeledBar, lineage *FitLineage, names []string, worked *bool) (*TradingModel, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if lineage == nil {
		return nil, fmt.Errorf("classifier fit has no verified training lineage")
	}
	if stage.candidate == nil {
		cfg := stage.worker.cfg
		candidate := NewTradingModel(cfg.Model, FeatureDim(cfg))
		candidate.SetStrategyNames(names)
		fit, err := candidate.newClassifierFit(ctx, rows)
		if err != nil {
			return nil, err
		}
		stage.candidate, stage.fit, stage.fitInputID = candidate, fit, lineage.DatasetSHA256
	} else if stage.fitInputID != lineage.DatasetSHA256 {
		return nil, fmt.Errorf("staged classifier training data changed")
	}
	candidate, fit := stage.candidate, stage.fit
	if fit == nil {
		return candidate, nil
	}
	fitCtx := ctx
	// Leave the owner time to record a bounded deferral in the daily journal.
	if deadline, ok := ctx.Deadline(); ok {
		reserve := min(2*time.Second, time.Until(deadline)/10)
		var cancel context.CancelFunc
		fitCtx, cancel = context.WithDeadline(ctx, deadline.Add(-reserve))
		defer cancel()
	}
	before := fit.treeCount()
	err := fit.advance(fitCtx, candidate)
	if done := fit.treeCount(); done > before {
		*worked = true
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, fmt.Errorf("%w (classifier fit: %d of %d trees)", ErrHistoricalReadPending, done, 2*candidate.cfg.Trees)
		}
	}
	if err != nil {
		return nil, err
	}
	candidate.fit = cloneFit(lineage)
	candidate.generation++
	stage.fit = nil
	return candidate, nil
}

func (stage *catchUpClassifierStage) label(ctx context.Context, batch *trainingBatch, days []time.Time, observedAt time.Time, requireMaturity bool, worked *bool) error {
	for stage.completed < len(days) {
		day := days[stage.completed]
		if stage.completed == len(stage.days) {
			files, err := catchUpDayFiles(ctx, stage.worker.cfg, day)
			if err != nil {
				return err
			}
			stage.days = append(stage.days, catchUpClassifierDay{date: day, files: files})
		}
		current := &stage.days[stage.completed]
		for current.next < len(current.files) {
			ticker := strings.TrimSuffix(current.files[current.next], ".txt")
			rows, err := stage.worker.labelCatchUpDaySelected(ctx, day, stage.inputs, ticker, &stage.warmups)
			if err != nil && err != errCatchUpEmptyRawDay {
				return err
			}
			if requireMaturity {
				for _, row := range rows {
					if row.LabelKnownAt.After(observedAt) {
						return fmt.Errorf("EOD label is not yet observable")
					}
				}
			}
			if err := batch.appendContext(ctx, rows); err != nil {
				return err
			}
			if len(stage.inputs) > classifierRawInputsMaxFiles {
				return fmt.Errorf("catch-up raw input count exceeds storage boundary")
			}
			current.hasBars = current.hasBars || err == nil
			current.next++
			stage.points += len(rows)
			*worked = true
		}
		if !current.hasBars {
			return errCatchUpEmptyRawDay
		}
		id, err := putTrainingBlobContext(ctx, stage.worker.cfg, nil)
		if err != nil {
			return err
		}
		batch.files[day.Format("2006/01/02/")+".covered"] = id
		stage.completed++
		stage.worker.log("[aistrat] catch-up staged day " + day.Format(time.DateOnly))
		if err := workCheck(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Read and hash each source under the current allowance. A file's change time
// and identity fence the verified hash until publication, including a resumed
// attempt. Platforms without stable change times recheck content as before.
func (stage *catchUpClassifierStage) verify(ctx context.Context, inputs map[string]string, worked *bool) error {
	if !relabelStableRawIdentity {
		return workCheck(ctx)
	}
	keys := make([]string, 0, len(inputs))
	for path := range inputs {
		if _, ok := stage.verified[path]; !ok {
			keys = append(keys, path)
		}
	}
	sort.Strings(keys)
	for _, path := range keys {
		if err := workCheck(ctx); err != nil {
			return err
		}
		before, err := relabelRawStamp(path)
		if err != nil {
			return err
		}
		if !historicalReadFits(ctx, before.Size) {
			return ErrWorkBudget
		}
		if err := verifyRelabelRawStamp(ctx, path, inputs[path], before); err != nil {
			return err
		}
		stage.verified[path] = before
		*worked = true
	}
	return workCheck(ctx)
}

func (stage *catchUpClassifierStage) checkVerified(ctx context.Context, inputs map[string]string) error {
	if !relabelStableRawIdentity {
		_, err := verifyCatchUpInputs(ctx, stage.worker.cfg.BaseDir(), inputs)
		return err
	}
	for path := range inputs {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		actual, err := relabelRawStamp(path)
		stamp, ok := stage.verified[path]
		if err != nil || !ok || actual != stamp {
			return fmt.Errorf("catch-up raw source changed before publication")
		}
	}
	return workCheck(ctx)
}

func (stage *catchUpClassifierStage) checkCatalog(ctx context.Context) error {
	for _, day := range stage.days {
		files, err := catchUpDayFiles(ctx, stage.worker.cfg, day.date)
		if err != nil {
			return err
		}
		if !slices.Equal(day.files, files) {
			return fmt.Errorf("catch-up raw source changed for %s", day.date.Format(time.DateOnly))
		}
	}
	return nil
}
