package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
)

func archiveNativeInterval(interval int) int {
	switch interval {
	case 1, 10, 60, 1440:
		return interval
	}
	return 1
}

func archiveResult(state *archiveImportState, id string) HistoricalArchiveResult {
	return HistoricalArchiveResult{StateID: id, RequestID: state.RequestID, TrainingVersion: state.Target, Phase: state.Phase, NativeRows: state.Rows, Days: state.Days, Labeled: state.Labeled, DataComplete: state.Phase == "complete"}
}

// ImportHistoricalArchiveContext advances one bounded worker invocation. Every
// intermediate dataset/raw object stays private until the complete source has
// been verified. The normal research lease, review and input journal apply.
// Resume only from the exact returned StateID; it is not a trading authority.
func (s *AIStrategy) ImportHistoricalArchiveContext(parent context.Context, request HistoricalArchiveRequest, before string) (out HistoricalArchiveResult, cause error) {
	if s == nil {
		return out, fmt.Errorf("historical strategy required")
	}
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	id, err := archiveRequestID(s.cfg, request)
	if err != nil {
		return out, err
	}
	out.RequestID = id
	var state *archiveImportState
	if before != "" {
		state, err = s.readArchiveState(ctx, before)
		if err != nil {
			return out, err
		}
		if state.RequestID != id {
			return out, fmt.Errorf("historical continuation differs from fixed source")
		}
		out = archiveResult(state, before)
	}
	if state != nil && state.Phase == "complete" {
		view, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return out, err
		}
		for k, h := range state.Files {
			if view.Files[k] != h {
				return out, fmt.Errorf("completed historical partition changed")
			}
		}
		out.TrainingVersion = view.id
		return out, nil
	}
	// A research import cannot reserve or alter a store owned by a running raw
	// collector. Refuse before installing its multi-invocation research hold.
	releaseRaw, err := lockRawArchiveContext(ctx, s.cfg)
	if err != nil {
		return out, err
	}
	releaseRaw()
	priorResult := out
	_, cause = s.runWorkerResearchAt(ctx, work, "import_archive", archiveJournalDay(state, request), func(ctx context.Context, report *CatchUpReport) error {
		if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
			return err
		}
		storageIssue := s.storageError
		s.mu.RUnlock()
		if storageIssue != "" {
			return fmt.Errorf("historical import storage integrity hold")
		}
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return err
		}
		encoded, err := json.Marshal(struct {
			Schema  string
			Request HistoricalArchiveRequest
			Before  string
		}{"historical-archive-invocation-v1", request, before})
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, encoded); err != nil {
			return err
		}
		if state != nil {
			raw, err := trainingReadContext(ctx, archiveStatePath(s.cfg, before), trainingMaxBytes)
			if err != nil {
				return err
			}
			if _, err := offlineInputContext(ctx, s.cfg, raw); err != nil {
				return err
			}
		}
		if state == nil {
			view, err := readTrainingSnapshotContext(ctx, s.cfg)
			if err != nil {
				return err
			}
			configuration, err := s.ResearchConfigurationID()
			if err != nil {
				return err
			}
			binary, err := dailyBinaryIdentity(ctx)
			if err != nil {
				return err
			}
			state = &archiveImportState{Schema: "historical-archive-state-v1", Storage: rawStorageID(s.cfg), Configuration: configuration, Binary: binary, RequestID: id, Request: request, Base: view.id, BaseFiles: copyTrainingFiles(view), BaseModel: view.Model, BaseLegacy: view.legacy, Files: map[string]string{}, RawFiles: map[string]string{}, Phase: "read"}
		}
		current, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		if current.id != state.Base && (state.Target == "" || current.id != state.Target) {
			return fmt.Errorf("training store changed during historical staging")
		}
		if err := archiveEnsureHold(ctx, s.cfg, id); err != nil {
			return err
		}
		loggedDays := state.Days
		save := func() error {
			state.ParentState = out.StateID
			id, err := saveArchiveState(ctx, s, state)
			if err != nil {
				return err
			}
			out = archiveResult(state, id)
			report.Days = state.Days
			report.Labeled = state.Labeled
			report.WorkflowComplete = out.DataComplete
			report.Phase = "import_archive_" + state.Phase
			s.log("[aistrat] historical archive checkpoint committed state=" + id)
			if state.Days > loggedDays {
				s.log("[aistrat] historical import day committed scope=isolated_staging")
				loggedDays = state.Days
			}
			return nil
		}
		if state.Phase == "copy" {
			return s.copyArchiveContext(ctx, state, work.limits.MaxDays, save)
		}
		if state.Phase == "publish" {
			if state.Target == "" || state.CopyIndex != len(archiveKeys(state)) {
				return fmt.Errorf("historical publication was not prepared")
			}
			stored, err := withTrainingUpdateContext(ctx, s.cfg, func(view *trainingSnapshot) (*trainingSnapshot, error) {
				if view.id == state.Target {
					return view, nil
				}
				if view.id != state.Base {
					return nil, fmt.Errorf("historical publication base changed")
				}
				files := archiveCloneMap(state.BaseFiles)
				for k, v := range state.Files {
					files[k] = v
				}
				return commitTrainingContext(ctx, view, files, state.BaseModel)
			})
			if err != nil {
				return err
			}
			if stored.id != state.Target {
				return fmt.Errorf("historical publication differs from prepared target")
			}
			s.log("[aistrat] historical archive dataset published target=" + stored.id)
			state.Phase = "complete"
			if err := save(); err != nil {
				return err
			}
			return archiveClearHold(ctx, s.cfg, state.RequestID)
		}
		limits := moex.CandleLimits{MaxRows: work.limits.MaxRows, MaxBytes: work.limits.MaxInputBytes, MaxRequests: work.limits.MaxInputFiles}
		observed := moex.WithCandleReadObserver(ctx, func(_ string, raw []byte) error { _, err := offlineInputContext(ctx, s.cfg, raw); return err })
		daysThisCall := 0
		for {
			if state.Cursor.Complete {
				if len(state.Pending) > 0 {
					if daysThisCall >= work.limits.MaxDays {
						return save()
					}
					if err := s.finishArchiveDay(ctx, state); err != nil {
						return err
					}
					daysThisCall++
					if err := save(); err != nil {
						return err
					}
				}
				if len(state.RawFiles) == 0 {
					return fmt.Errorf("historical source contains no closed observations")
				}
				state.Phase = "copy"
				state.CopyIndex = 0
				return save()
			}
			rows, next, err := moex.ReadCapturedCandlePage(observed, request.Root, request.Source, limits, state.Cursor)
			if err != nil {
				if errors.Is(err, moex.ErrCandleBudget) {
					return errors.Join(ErrWorkBudget, err)
				}
				return err
			}
			if next.SnapshotID != request.Snapshot || state.PageHash != "" && state.PageHash != next.Previous {
				return fmt.Errorf("historical capture version/page changed")
			}
			if state.InPage > len(rows) {
				return fmt.Errorf("historical in-page cursor outside observations")
			}
			state.PageHash = next.Previous
			for state.InPage < len(rows) {
				c := rows[state.InPage]
				if c.Begin.Before(request.Source.From) || c.Begin.After(request.Source.Through) {
					state.InPage++
					continue
				}
				if len(state.Pending) > 0 && dayKeyOf(c.Begin) != dayKeyOf(state.Pending[0].Time) {
					if daysThisCall >= work.limits.MaxDays {
						return save()
					}
					if err := s.finishArchiveDay(ctx, state); err != nil {
						return err
					}
					daysThisCall++
					if err := save(); err != nil {
						return err
					}
					if daysThisCall >= work.limits.MaxDays {
						return nil
					}
				}
				if len(state.Pending) >= work.limits.MaxPendingRows {
					return ErrWorkBudget
				}
				if int64(c.Volume) > int64(1)<<53 {
					return fmt.Errorf("historical volume cannot be represented exactly by feature format")
				}
				if err := workSpend(ctx, "", 0, 1); err != nil {
					return err
				}
				state.Pending = append(state.Pending, Bar{Time: c.Begin, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume), DurationMinutes: archiveNativeInterval(request.Source.Interval)})
				state.Rows++
				state.InPage++
			}
			state.Cursor = next
			state.InPage = 0
			state.PageHash = ""
			if err := save(); err != nil {
				return err
			}
		}
	})
	if cause != nil && out.DataComplete {
		out = priorResult
	}
	return out, cause
}

// HistoricalArchivePendingContext is bounded read-only recovery metadata.
func (s *AIStrategy) HistoricalArchivePendingContext(parent context.Context) (string, error) {
	if s == nil {
		return "", fmt.Errorf("historical strategy required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return "", err
	}
	defer cancel()
	return archiveReadHold(withResearchCapture(ctx, nil), s.cfg)
}

func (s *AIStrategy) finishArchiveDay(ctx context.Context, state *archiveImportState) error {
	native := archiveNativeInterval(state.Request.Source.Interval)
	closed, _, err := ResampleClosed(state.Pending, native, state.Request.Source.Interval, state.Request.Source.Through)
	if err != nil {
		return err
	}
	if len(closed) == 0 {
		state.Pending = nil
		return nil
	}
	analysis, _, err := ResampleClosed(closed, state.Request.Source.Interval, s.cfg.AnalysisIntervalMin, state.Request.Source.Through)
	if err != nil {
		return err
	}
	stream, err := NewHistoricalFeatureStream(s.cfg, state.Request.Source.Ticker, state.Feature, state.FeatureHash)
	if err != nil {
		return err
	}
	var records []BarRecord
	for _, bar := range analysis {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		record, ready, err := stream.Push(ctx, bar)
		if err != nil {
			return err
		}
		if ready {
			records = append(records, record)
		}
	}
	feature, hash, err := stream.Checkpoint()
	if err != nil {
		return err
	}
	labels := s.anl.TrainingBars(records)
	for _, row := range labels {
		if row.LabelKnownAt.After(state.Request.Source.Through) {
			return fmt.Errorf("historical stream label unavailable at fixed as-of")
		}
	}
	staging := archiveStaging(s.cfg, state.RequestID)
	if len(labels) > 0 {
		for _, row := range labels {
			key, err := trainingLabelKey(row)
			if err != nil {
				return err
			}
			if _, exists := state.Files[key]; !exists {
				if prior, exists := state.BaseFiles[key]; exists {
					raw, err := trainingBlobContext(ctx, s.cfg, prior)
					if err != nil {
						return err
					}
					id, err := putTrainingBlobContext(ctx, staging, raw)
					if err != nil {
						return err
					}
					state.Files[key] = id
				}
			}
		}
		if err := appendTrainingRowsContext(ctx, staging, state.Files, labels, func(key string) ([]byte, error) {
			if h, ok := state.Files[key]; ok {
				return trainingBlobContext(ctx, staging, h)
			}
			if h, ok := state.BaseFiles[key]; ok {
				return trainingBlobContext(ctx, s.cfg, h)
			}
			return nil, nil
		}); err != nil {
			return err
		}
	}
	var raw bytes.Buffer
	for _, row := range rawObservations(state.Request.Source.Ticker, closed) {
		raw.WriteString(encodeLine(row))
	}
	if err := workSpend(ctx, "", int64(raw.Len()), 0); err != nil {
		return err
	}
	rawID, err := putTrainingBlobContext(ctx, staging, raw.Bytes())
	if err != nil {
		return err
	}
	key := closed[0].Time.In(mskZone).Format("2006/01/02") + "/" + state.Request.Source.Ticker + ".txt"
	if _, exists := state.RawFiles[key]; exists {
		return fmt.Errorf("historical day duplicated during stream")
	}
	state.RawFiles[key] = rawID
	state.Labeled += len(labels)
	state.Days++
	state.Feature, state.FeatureHash = feature, hash
	state.Pending = nil
	return nil
}

func (s *AIStrategy) copyArchiveContext(ctx context.Context, state *archiveImportState, maximum int, save func() error) error {
	keys := archiveKeys(state)
	staging := archiveStaging(s.cfg, state.RequestID)
	for processed := 0; state.CopyIndex < len(keys) && processed < maximum; processed++ {
		parts := strings.SplitN(keys[state.CopyIndex], "/", 2)
		kind, key := parts[0], parts[1]
		digest := state.Files[key]
		if kind == "raw" {
			digest = state.RawFiles[key]
		}
		raw, err := trainingBlobContext(ctx, staging, digest)
		if err != nil {
			return err
		}
		if kind == "label" {
			id, err := putTrainingBlobContext(ctx, s.cfg, raw)
			if err != nil || id != digest {
				return fmt.Errorf("historical label copy failed: %w", err)
			}
		} else {
			release, err := lockRawArchiveContext(ctx, s.cfg)
			if err != nil {
				return err
			}
			path := filepath.Join(s.cfg.BaseDir(), "raw", filepath.FromSlash(key))
			prior, readErr := trainingReadContext(ctx, path, trainingMaxBytes)
			if readErr == nil && !bytes.Equal(prior, raw) {
				release()
				return fmt.Errorf("existing historical raw differs; explicit new-version resolution required")
			}
			if readErr != nil && !os.IsNotExist(readErr) {
				release()
				return readErr
			}
			if os.IsNotExist(readErr) {
				if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
					release()
					return err
				}
				if err := durablefile.Write(path, raw, 0600); err != nil {
					release()
					return err
				}
			}
			copied, err := trainingReadContext(ctx, path, trainingMaxBytes)
			release()
			if err != nil || trainingHash(copied) != digest {
				return fmt.Errorf("historical raw copy unverified: %w", err)
			}
		}
		state.CopyIndex++
		if err := save(); err != nil {
			return err
		}
	}
	if state.CopyIndex == len(keys) {
		files := archiveCloneMap(state.BaseFiles)
		for k, v := range state.Files {
			files[k] = v
		}
		same := !state.BaseLegacy && len(files) == len(state.BaseFiles)
		if same {
			for k, v := range files {
				if state.BaseFiles[k] != v {
					same = false
					break
				}
			}
		}
		if same {
			state.Target = state.Base
		} else {
			raw, err := json.Marshal(trainingManifest{Version: 1, Parent: state.Base, Files: files, Model: state.BaseModel})
			if err != nil {
				return err
			}
			id, err := putTrainingBlobContext(ctx, s.cfg, raw)
			if err != nil {
				return err
			}
			if _, err := trainingBlobContext(ctx, s.cfg, id); err != nil {
				return err
			}
			state.Target = id
		}
		state.Phase = "publish"
		return save()
	}
	return nil
}

// RetireHistoricalArchiveContext abandons only this staged research operation.
// Its immutable evidence/objects remain; selected data and models are untouched.
func (s *AIStrategy) RetireHistoricalArchiveContext(parent context.Context, requestID, reason string) error {
	if s == nil || !trainingDigest(requestID) || strings.TrimSpace(reason) == "" || len(reason) > 2000 {
		return fmt.Errorf("exact historical request and retirement reason required")
	}
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = s.runWorkerResearch(ctx, work, "import_archive", func(ctx context.Context, report *CatchUpReport) error {
		raw, _ := json.Marshal(struct{ Schema, Request, Reason string }{"historical-archive-retirement-v1", requestID, reason})
		if _, err := offlineInputContext(ctx, s.cfg, raw); err != nil {
			return err
		}
		if err := archiveClearHold(ctx, s.cfg, requestID); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return err
}
