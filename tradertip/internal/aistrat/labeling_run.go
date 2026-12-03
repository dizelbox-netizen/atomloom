package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"tradertip/internal/strategy"
)

// Synchronous full-history research. Staged progress is private; only the final
// classifier/data transaction changes the active training snapshot.
func (s *AIStrategy) LabelAllAndRetrainContext(parent context.Context) (out LabelAllAndRetrainResult, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		out.Error = err.Error()
		out.ResourceDeferred = errors.Is(err, ErrWorkBudget) || errors.Is(err, context.DeadlineExceeded)
		return out, err
	}
	defer cancel()
	defer func() {
		out.Usage = work.snapshot()
		if cause != nil {
			out.Error = cause.Error()
		}
	}()
	report, cause := s.runWorkerResearch(ctx, work, "full_relabel", func(ctx context.Context, report *CatchUpReport) (taskCause error) {
		defer func() {
			if actual := workCheck(ctx); taskCause != nil && actual != nil {
				taskCause = actual
			}
		}()

		taskStartUsage := work.snapshot()
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return err
		}
		if !s.labelMu.TryLock() {
			return fmt.Errorf("переразметка уже выполняется")
		}
		defer s.labelMu.Unlock()
		s.log("[aistrat] начата переразметка")
		if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
			return err
		}
		previous := s.mdl
		if s.storageError != "" {
			s.mu.RUnlock()
			return fmt.Errorf("training storage integrity hold; explicit recovery required")
		}
		if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
			s.mu.RUnlock()
			return err
		}
		generation, names := previous.generation, append([]string(nil), previous.names...)
		previous.mu.RUnlock()
		s.mu.RUnlock()
		batch, err := beginTrainingBatchContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		batch.requireCleanStorage = true
		stage, head, err := readRelabelStageContext(ctx, s.cfg)
		if err != nil {
			return fmt.Errorf("relabel progress unavailable; explicit recovery required: %w", err)
		}
		_, current, err := relabelCurrentOrigin(ctx, s.cfg)
		if err != nil {
			return err
		}
		if stage != nil {
			published, err := relabelStageWasPublishedContext(ctx, s.cfg, head, stage)
			if err != nil {
				return err
			}
			if published {
				stage = nil // A new explicit rebuild has its own baseline and catalog.
			}
		}
		if stage != nil && stage.Base != batch.base.id {
			// A completed prior rebuild starts a new explicit research request.
			// A partial stage may never silently rebase onto another publication.
			if stage.Done != len(stage.Days) || !stage.Ready || batch.base.Parent != stage.Base || batch.base.Model != stage.ReadyModel {
				return fmt.Errorf("training snapshot changed during staged full relabel; prior progress retained")
			}
			stagedFiles, _, err := newRelabelHistory(s.cfg, stage).collect(ctx, "")
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(stagedFiles, batch.base.Files) {
				return fmt.Errorf("training snapshot changed during staged full relabel; prior progress retained")
			}
			stage = nil
		}
		if stage != nil && (stage.Config != current.ConfigSHA256 || stage.Binary != current.NamedBinarySHA256 || stage.BaseModel != batch.base.Model || !reflect.DeepEqual(stage.Names, names)) {
			return fmt.Errorf("staged full relabel configuration/model changed; prior progress retained")
		}
		out.Resumed = stage != nil
		if stage == nil {
			files, days, err := fullRelabelDaysContext(ctx, s.cfg)
			if err != nil {
				return err
			}
			if len(days) == 0 {
				return fmt.Errorf("нет сырых данных для переразметки; прежний датасет сохранён")
			}
			asOf := time.Now()
			latest, _ := time.ParseInLocation("2006-01-02", days[len(days)-1], mskZone)
			if latest.After(forecastDate(asOf)) {
				return fmt.Errorf("future raw day cannot be used for full relabeling")
			}
			catalog, err := json.Marshal(files)
			if err != nil {
				return err
			}
			catalogID, err := putTrainingBlobContext(ctx, s.cfg, catalog)
			if err != nil {
				return err
			}
			stage = &fullRelabelStage{
				Schema: fullRelabelMonthlyStage, Storage: rawStorageID(s.cfg), Base: batch.base.id, BaseModel: batch.base.Model,
				Config: current.ConfigSHA256, Binary: current.NamedBinarySHA256, Names: names, AsOf: asOf, Days: days,
				Catalog: files, CatalogID: catalogID, FitRows: map[string]string{}, History: map[string]string{},
			}
		}
		request, err := json.Marshal(struct {
			Schema  string    `json:"schema"`
			AsOf    time.Time `json:"as_of"`
			Names   []string  `json:"strategy_names"`
			Resumed bool      `json:"resumed"`
		}{"full-relabel-request-v1", stage.AsOf, names, out.Resumed})
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, request); err != nil {
			return err
		}
		out.Days, out.Points, out.ProcessedDays, out.RemainingDays = len(stage.Days), stage.Points, stage.Done, len(stage.Days)-stage.Done
		report.PlannedDays, report.Days, report.Labeled, report.RemainingDays = out.Days, out.ProcessedDays, out.Points, out.RemainingDays
		out.ProcessedFiles, out.TotalFiles = relabelFileProgress(stage)
		out.RemainingFiles = out.TotalFiles - out.ProcessedFiles
		report.RelabelCompletedFiles, report.RelabelTotalFiles = out.ProcessedFiles, out.TotalFiles
		if head != nil && out.Resumed {
			out.StageID = head.Stage
			out.StagingSaved = true
			report.RelabelStageID = head.Stage
		}
		cfg := s.cfg.Clone()
		history := newRelabelHistory(cfg, stage)
		worker := &AIStrategy{cfg: cfg, rec: NewDataRecorder(cfg, s.log), anl: NewDayAnalyzer(cfg, nil, s.log), stratSetVal: strategy.NewSet(strategy.SetConfig{})}
		last, _ := time.ParseInLocation("2006-01-02", stage.Days[len(stage.Days)-1], mskZone)
		win := cfg.Model.RetrainWindowDays
		if win <= 0 {
			win = 30
		}
		cut := last.AddDate(0, 0, -win)
		processed := 0
		processedUnits := 0
		checkedDay := ""
		for stage.Done < len(stage.Days) && processed < work.limits.MaxDays {
			key := stage.Days[stage.Done]
			day, _ := time.ParseInLocation("2006-01-02", key, mskZone)
			// On resume, check the day being labeled and the observed warmup
			// files against the frozen inventory. Publication still compares
			// the entire source catalog.
			if out.Resumed && key != checkedDay {
				if err := verifyRelabelDayCatalog(ctx, cfg, day, stage.Catalog[key]); err != nil {
					return err
				}
				checkedDay = key
			}
			ticker := strings.TrimSuffix(stage.Catalog[key][stage.NextTicker], ".txt")
			inputs := map[string]string{}
			labeled, err := worker.labelCatchUpDaySelected(ctx, day, inputs, ticker, nil)
			if err != nil {
				return err
			}
			for _, row := range labeled {
				if row.LabelKnownAt.After(stage.AsOf) {
					return fmt.Errorf("full relabel contains an unobservable label")
				}
			}
			if err := history.recordInputs(ctx, inputs); err != nil {
				return err
			}
			if _, err := verifyCatchUpInputs(ctx, cfg.BaseDir(), inputs); err != nil {
				return err
			}
			labelID, err := history.append(ctx, day, labeled)
			if err != nil {
				return err
			}
			if !day.Before(cut) {
				if err := appendRelabelFittingChunk(ctx, cfg, stage, key, labelID, labeled); err != nil {
					return err
				}
			}
			stage.NextTicker++
			processedUnits++
			completedDay := stage.NextTicker == len(stage.Catalog[key])
			if completedDay {
				stage.NextTicker = 0
				stage.Done++
				processed++
			}

			stage.Points += len(labeled)
			if err := history.flush(ctx); err != nil {
				return err
			}
			head, err = saveRelabelStageContext(ctx, cfg, stage, head)
			if err != nil {
				return err
			}
			out.StagingSaved, out.StageID = true, head.Stage
			out.ProcessedDays, out.Points, out.RemainingDays = stage.Done, stage.Points, len(stage.Days)-stage.Done
			report.RelabelStageID, report.Days, report.Labeled, report.RemainingDays = head.Stage, out.ProcessedDays, out.Points, out.RemainingDays
			out.ProcessedFiles, out.TotalFiles = relabelFileProgress(stage)
			out.RemainingFiles = out.TotalFiles - out.ProcessedFiles
			report.RelabelCompletedFiles, report.RelabelTotalFiles = out.ProcessedFiles, out.TotalFiles
			s.log("[aistrat] full relabel staged ticker " + key + " " + ticker)
			if completedDay {
				s.log("[aistrat] full relabel staged day " + key)
			}
			if err := workCheck(ctx); err != nil {
				return err
			}
			if stage.Done < len(stage.Days) && relabelShouldYield(ctx, taskStartUsage) {
				return ErrWorkBudget
			}
		}
		if stage.Done < len(stage.Days) {
			return ErrWorkBudget
		}
		if !stage.FinalPrepared && relabelNeedsFinalPhaseTurn(ctx, taskStartUsage) {
			report.Phase = "full_relabel_fitting_pending"
			if processedUnits == 0 {
				stage.FinalPrepared = true
				head, err = saveRelabelStageContext(ctx, cfg, stage, head)
				if err != nil {
					return err
				}
				out.StageID, report.RelabelStageID = head.Stage, head.Stage
				out.StagingSaved = true
			}
			return ErrWorkBudget
		}
		if stage.Points == 0 {
			return fmt.Errorf("нет размеченных точек — нечего обучать")
		}
		// Historical labels retain their staged receipts. The model receipt
		// describes the fitting window and its bounded feature warmup.
		warmupCut := cut.AddDate(0, 0, -14-sessAnchorScanBack).Format("2006/01/02")
		labeledFiles, fitInputs, err := history.collect(ctx, warmupCut)
		if err != nil {
			return err
		}
		batch.files = labeledFiles
		var sourceKeys []string
		if stage.Verification != nil || relabelStableRawIdentity && len(fitInputs) != 0 &&
			(stage.Ready || len(fitInputs) > min(4096, work.limits.MaxInputFiles/2)) {
			var inputsID string
			sourceKeys, inputsID, err = relabelVerificationPlan(fitInputs)
			if err != nil {
				return err
			}
			verification := stage.Verification
			if verification == nil {
				verification = &relabelVerification{InputsSHA256: inputsID, Total: len(sourceKeys)}
				stage.Ready, stage.ReadyModel = false, ""
			}
			if verification.InputsSHA256 != inputsID || verification.Total != len(sourceKeys) {
				return fmt.Errorf("relabel source verification input map changed")
			}
			out.VerifiedSources, out.TotalSources = verification.Verified, verification.Total
			shouldYield := func() bool { return relabelSourceVerificationShouldYield(ctx, taskStartUsage) }
			for verification.Verified < verification.Total {
				report.Phase = "full_relabel_verifying_sources"
				if err := verifyRelabelSourcePart(ctx, cfg, sourceKeys, fitInputs, verification, shouldYield); err != nil {
					return err
				}
				stage.Verification = verification
				head, err = saveRelabelStageContext(ctx, cfg, stage, head)
				if err != nil {
					return err
				}
				out.StagingSaved = true
				out.StageID, report.RelabelStageID = head.Stage, head.Stage
				out.VerifiedSources = verification.Verified
				s.log(fmt.Sprintf("[aistrat] full relabel sources verified %d/%d", verification.Verified, verification.Total))
				if err := workCheck(ctx); err != nil {
					return err
				}
				if shouldYield() {
					return ErrWorkBudget
				}
			}
		}
		var fitting []LabeledBar
		for _, day := range stage.Days {
			id := stage.FitRows[day]
			if id == "" {
				continue
			}
			chunks, err := relabelFittingChunks(ctx, cfg, stage, id)
			if err != nil {
				return err
			}
			for _, chunkID := range chunks {
				rows, err := readRelabelFittingChunk(ctx, cfg, day, chunkID, labeledFiles)
				if err != nil {
					return err
				}
				for _, row := range rows {
					if err := workSpend(ctx, "", 0, 1); err != nil {
						return err
					}
					if row.Bar.Time.In(mskZone).Format("2006-01-02") != day || !trainingOHLC(row.Bar) || row.LabelKnownAt.IsZero() || row.LabelKnownAt.After(stage.AsOf) {
						return fmt.Errorf("invalid staged fitting row")
					}
				}
				fitting = append(fitting, rows...)
			}
		}
		latest := latestLabelObservation(fitting)
		ds := s.trimWindow(fitting, latest)
		train, val := s.splitVal(ds, latest)
		out.Train, out.Val = len(train), len(val)
		var candidate *TradingModel
		if len(train) > 0 {
			candidate = NewTradingModel(cfg.Model, FeatureDim(cfg))
			candidate.SetStrategyNames(names)
			if err := candidate.trainContext(ctx, train, true); err != nil {
				return err
			}
			if err := candidate.fit.bindRawInputs(ctx, cfg, fitInputs); err != nil {
				return err
			}
			if len(val) > 0 {
				out.Eval, err = candidate.evaluateCandidateContext(ctx, val)
				if err != nil {
					return err
				}
				out.Net, err = candidate.EvaluateNetContext(ctx, val, .3)
				if err != nil {
					return err
				}
			}
			raw, err := candidate.modelBytes()
			if err != nil {
				return err
			}
			stage.ReadyModel, err = putTrainingBlobContext(ctx, cfg, raw)
			if err != nil {
				return err
			}
		} else {
			stage.ReadyModel = batch.base.Model
		}
		stage.Ready = true
		head, err = saveRelabelStageContext(ctx, cfg, stage, head)
		if err != nil {
			return err
		}
		out.StageID, report.RelabelStageID = head.Stage, head.Stage
		s.log("[aistrat] full relabel candidate ready; publication pending")
		currentFiles, _, err := fullRelabelDaysContext(ctx, cfg)
		if err != nil {
			return err
		}
		if !relabelCatalogMatches(stage, currentFiles) {
			return fmt.Errorf("full relabel raw file set changed before publication")
		}
		if stage.Verification != nil {
			if err := checkRelabelSourceStamps(ctx, cfg, sourceKeys, fitInputs, stage.Verification); err != nil {
				return err
			}
			report.RawSourceSHA256 = stage.Verification.InputsSHA256
		} else {
			inputs := make(map[string]string, len(fitInputs))
			for rel, hash := range fitInputs {
				inputs[filepath.Join(cfg.BaseDir(), filepath.FromSlash(rel))] = hash
			}
			report.RawSourceSHA256, err = verifyCatchUpInputs(ctx, cfg.BaseDir(), inputs)
			if err != nil {
				return err
			}
		}
		report.RawSourceFiles = len(fitInputs)
		if err := s.publishTrainingContext(ctx, previous, generation, candidate, ds, batch); err != nil {
			return err
		}
		out.DatasetUpdated, out.ModelUpdated = true, candidate != nil
		report.Published, report.ModelTrained, report.Phase = true, out.ModelUpdated, "full_relabel_committed"
		s.log("[aistrat] full relabel publication committed")
		if err := s.applyOfflineAccuracyContext(ctx, out.Eval); err != nil {
			return err
		}
		out.WorkflowComplete, report.WorkflowComplete = true, true
		return nil
	})
	if report != nil {
		out.ResourceDeferred = report.ResourceDeferred
	}
	return out, cause
}
