package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/durablefile"
)

type BackfillResult struct {
	TrainingMaintenanceResult
	ReceiptID     string `json:"receipt_id,omitempty"`
	RawFiles      int    `json:"raw_files"`
	RawBars       int    `json:"raw_bars"`
	Labeled       int    `json:"labeled"`
	Added         int    `json:"added"`
	RemainingDays int    `json:"remaining_days"`
	NextAfterDay  string `json:"next_after_day,omitempty"`
}

func (s *AIStrategy) BackfillTickerAtContext(ctx context.Context, ticker string, bars []Bar, source int, at time.Time) (BackfillResult, error) {
	return s.BackfillTickerRangeContext(ctx, ticker, bars, source, at, "")
}

// Reuse the same source/as-of and advance afterDay only from a returned cursor.
// Every invocation owns one existing work allowance and one research journal.
// Analysis retains the complete supplied prefix, including warmup/context days.
func (s *AIStrategy) BackfillTickerRangeContext(parent context.Context, ticker string, bars []Bar, source int, at time.Time, afterDay string) (out BackfillResult, cause error) {
	if !trainingTicker(ticker) || at.IsZero() || at.After(time.Now()) || source <= 0 {
		return out, fmt.Errorf("invalid historical import request")
	}
	if afterDay != "" {
		parsed, err := time.ParseInLocation("2006-01-02", afterDay, mskZone)
		if err != nil || parsed.Format("2006-01-02") != afterDay {
			return out, fmt.Errorf("invalid historical import cursor")
		}
	}
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	out.Operation = "import_backfill"
	_, cause = s.runWorkerResearch(ctx, work, "import_backfill", func(ctx context.Context, report *CatchUpReport) error {
		owned := make([]Bar, 0, min(len(bars), work.limits.MaxRows))
		for _, bar := range bars {
			encoded, err := json.Marshal(bar)
			if err != nil {
				return err
			}
			if err := workSpend(ctx, "", int64(len(encoded)), 1); err != nil {
				return err
			}
			owned = append(owned, bar)
		}
		request := historicalImportInput{"historical-import-input-v1", "caller_supplied_observations", ticker, afterDay, source, at, owned}
		raw, err := json.Marshal(request)
		if err != nil {
			return err
		}
		raw, err = offlineInputContext(ctx, s.cfg, raw)
		if err != nil {
			return err
		}
		if json.Unmarshal(raw, &request) != nil {
			return fmt.Errorf("invalid captured historical import")
		}
		closed, _, err := ResampleClosed(request.Bars, source, source, at)
		if err != nil {
			return err
		}
		if len(closed) == 0 {
			report.WorkflowComplete = true
			return nil
		}
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return err
		}
		release, err := lockRawArchiveContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		defer release()
		before, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		out.Before, out.After = before.id, before.id
		expected := before.id
		byDay := map[string][]BarRecord{}
		var days []string
		for _, row := range rawObservations(ticker, closed) {
			if err := workCheck(ctx); err != nil {
				return err
			}
			key := row.Bar.Time.In(mskZone).Format("2006-01-02")
			if _, exists := byDay[key]; !exists {
				days = append(days, key)
			}
			byDay[key] = append(byDay[key], row)
		}
		// A supplied-source import cannot consult the recorder's untracked raw
		// files/cache for session anchors. Use only preceding supplied sessions;
		// identical input then stays identical across process/day boundaries.
		analysis, err := historicalRecordsContext(ctx, s.cfg, ticker, resampleBarsToMin(closed, s.cfg.AnalysisIntervalMin))
		if err != nil {
			return err
		}
		if err := workCheck(ctx); err != nil {
			return err
		}
		anByDay := map[string][]BarRecord{}
		for _, row := range analysis {
			key := row.Bar.Time.In(mskZone).Format("2006-01-02")
			anByDay[key] = append(anByDay[key], row)
		}
		if afterDay != "" {
			if _, exists := byDay[afterDay]; !exists {
				return fmt.Errorf("historical import cursor is outside the supplied source")
			}
		}
		var pending []string
		for _, day := range days {
			if day > afterDay {
				pending = append(pending, day)
			}
		}
		out.RemainingDays = len(pending)
		out.NextAfterDay = afterDay
		outputs := map[string]string{}
		report.PlannedDays, report.RemainingDays = len(pending), len(pending)
		for _, key := range pending {
			if report.Days >= work.limits.MaxDays {
				return ErrWorkBudget
			}
			if err := workCheck(ctx); err != nil {
				return err
			}
			path := filepath.Join(s.cfg.BaseDir(), "raw", strings.ReplaceAll(key, "-", "/"), ticker+".txt")
			var content strings.Builder
			for _, row := range byDay[key] {
				if err := workCheck(ctx); err != nil {
					return err
				}
				content.WriteString(encodeLine(row))
			}
			if _, err := trainingReadContext(ctx, path, trainingMaxBytes); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := workSpend(ctx, path, int64(content.Len()), 0); err != nil {
				return err
			}
			if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
				return err
			}
			if err := trainingMkdir(filepath.Dir(path)); err != nil {
				return err
			}
			if err := durablefile.Write(path, []byte(content.String()), 0600); err != nil {
				return err
			}
			out.RawFiles++
			out.RawBars += len(byDay[key])
			var labeled []LabeledBar
			if len(byDay[key]) >= 5 && len(anByDay[key]) >= 2 {
				labeled = s.anl.TrainingBars(anByDay[key])
			}
			if err := workCheck(ctx); err != nil {
				return err
			}
			for _, row := range labeled {
				if row.LabelKnownAt.After(at) {
					return fmt.Errorf("import label is unavailable at the declared observation time")
				}
			}
			if len(labeled) > 0 {
				if err := s.appendImportedLabelsContext(ctx, expected, labeled, &out); err != nil {
					return err
				}
				expected = out.After
			}
			relative, err := filepath.Rel(s.cfg.BaseDir(), path)
			if err != nil {
				return err
			}
			outputs[filepath.ToSlash(relative)] = trainingHash([]byte(content.String()))
			acknowledged := out
			acknowledged.NextAfterDay, acknowledged.RemainingDays = key, out.RemainingDays-1
			receipt, err := saveBackfillProgressContext(ctx, s.cfg, request, acknowledged, outputs)
			if err != nil {
				return err
			}
			out.NextAfterDay, out.RemainingDays, out.ReceiptID = key, acknowledged.RemainingDays, receipt
			report.Days++
			report.Labeled, report.RemainingDays = out.Labeled, out.RemainingDays
			report.Phase = "import_backfill_committed"
			s.log("[aistrat] historical import day committed day=" + key)
		}
		if len(pending) == 0 {
			out.ReceiptID, err = saveBackfillProgressContext(ctx, s.cfg, request, out, outputs)
			if err != nil {
				return err
			}
		}
		observed, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, observed); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

// Store publication and the owned memory view share the existing strategy
// mutex. Repeated imports never multiply the same timestamp in memory.
func (s *AIStrategy) appendImportedLabelsContext(ctx context.Context, expected string, rows []LabeledBar, out *BackfillResult) error {
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if s.storageError != "" {
		return fmt.Errorf("training storage integrity hold; explicit recovery required")
	}
	raw, err := offlineDatasetBytesContext(ctx, s.dataset)
	if err != nil {
		return err
	}
	raw, err = offlineInputContext(ctx, s.cfg, raw)
	if err != nil {
		return err
	}
	var memory struct{ Rows []LabeledBar }
	if json.Unmarshal(raw, &memory) != nil {
		return fmt.Errorf("invalid import memory snapshot")
	}
	seen := map[string]string{}
	for _, row := range memory.Rows {
		seen[row.Ticker+"/"+row.Bar.Time.UTC().Format(time.RFC3339Nano)] = canonicalTrainingRow(row)
	}
	added := 0
	for _, row := range rows {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		key, canonical := row.Ticker+"/"+row.Bar.Time.UTC().Format(time.RFC3339Nano), canonicalTrainingRow(row)
		if prior, ok := seen[key]; ok {
			if prior != canonical {
				return fmt.Errorf("conflicting imported memory record")
			}
			continue
		}
		seen[key] = canonical
		memory.Rows = append(memory.Rows, row)
		added++
	}
	stored, err := withTrainingUpdateContext(ctx, s.cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
		if current.id != expected {
			return nil, fmt.Errorf("training snapshot changed during historical import")
		}
		files := copyTrainingFiles(current)
		if err := appendTrainingRowsContext(ctx, s.cfg, files, rows, func(key string) ([]byte, error) { return current.fileContext(ctx, key) }); err != nil {
			return nil, err
		}
		return commitTrainingContext(ctx, current, files, current.Model)
	})
	if err != nil {
		return err
	}
	s.dataset = memory.Rows
	out.Committed = out.Committed || stored.id != expected
	out.After = stored.id
	out.Labeled += len(rows)
	out.Added += added
	return nil
}
