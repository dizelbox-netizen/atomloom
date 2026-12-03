package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/strategy"
)

// No goroutine remains queued to mutate state after its caller has canceled.
func catchUpLock(ctx context.Context, try func() bool) error {
	if ctx == nil {
		return fmt.Errorf("catch-up context required")
	}
	for {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if try() {
			return nil
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return workCheck(ctx)
		case <-timer.C:
		}
	}
}

func (s *AIStrategy) unlearnedRawDaysFromSnapshot(ctx context.Context, view *trainingSnapshot, now time.Time) ([]time.Time, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	root, err := s.cfg.Dir("raw")
	if err != nil {
		return nil, err
	}
	if err := historicalSafeRoot(root); err != nil {
		return nil, err
	}
	win := s.cfg.Model.CatchUpWindowDays
	if win <= 0 {
		win = 90
	}
	today := forecastDate(now)
	cut := today.AddDate(0, 0, -win)
	var days []time.Time
	err = researchWalkDirContext(ctx, root, func(path string, de fs.DirEntry, err error) error {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if path != root && strings.HasPrefix(de.Name(), ".") {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("catch-up raw source contains a link")
		}
		if !de.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > 3 {
			return filepath.SkipDir
		}
		if len(parts) != 3 {
			return nil
		}
		day := strings.Join(parts, "-")
		date, err := time.ParseInLocation("2006-01-02", day, mskZone)
		if err != nil || date.Format("2006-01-02") != day {
			return fmt.Errorf("invalid catch-up raw date")
		}
		if !date.Before(cut) && date.Before(today) && !trainingDayCovered(view, date) {
			days = append(days, date)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })
	return days, nil
}

func catchUpTickerPath(cfg Config, day time.Time, ticker string) string {
	return filepath.Join(cfg.BaseDir(), "raw", day.In(mskZone).Format("2006/01/02"), ticker+".txt")
}

// Use a strict read for warmup too: unreadable or malformed previous data must
// not silently turn into an absent session and different training features.
func readCatchUpTicker(ctx context.Context, cfg Config, day time.Time, ticker string, inputs map[string]string) ([]Bar, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if !trainingTicker(ticker) {
		return nil, fmt.Errorf("invalid catch-up ticker")
	}
	path := catchUpTickerPath(cfg, day, ticker)
	raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	hash := ""
	if !missing {
		hash = trainingHash(raw)
	}
	if prior, ok := inputs[path]; ok && prior != hash {
		return nil, fmt.Errorf("catch-up raw source changed while reading")
	}
	inputs[path] = hash
	if missing {
		return nil, nil
	}
	var out []Bar
	for i, line := range strings.Split(string(raw), "\n") {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return nil, err
		}
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := trainingRaw(ticker, line, day)
		if err != nil {
			return nil, fmt.Errorf("raw %s line%d: %w", ticker, i+1, err)
		}
		if len(out) > 0 && !r.Bar.Time.After(out[len(out)-1].Time) {
			return nil, fmt.Errorf("unordered/duplicate catch-up bars")
		}
		out = append(out, r.Bar)
		// Minute-or-coarser candles cannot have more than this many distinct
		// observations in a civil day. This is an input invariant, not a session.
		if len(out) > 1440 {
			return nil, fmt.Errorf("catch-up ticker/day row boundary exceeded")
		}
	}
	return out, nil
}

func (s *AIStrategy) labelCatchUpDay(ctx context.Context, day time.Time, inputs map[string]string) ([]LabeledBar, error) {
	return s.labelCatchUpDaySelected(ctx, day, inputs, "", nil)
}

var errCatchUpEmptyRawDay = errors.New("empty raw day is not evidence of completed collection")

func catchUpDayFiles(ctx context.Context, cfg Config, day time.Time) ([]string, error) {
	root := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"))
	entries, err := researchReadDirContext(ctx, root)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 || !trainingTicker(strings.TrimSuffix(name, ".txt")) {
			return nil, fmt.Errorf("invalid catch-up raw filename")
		}
		files = append(files, name)
	}
	return files, nil
}

const catchUpWarmupMaxBars = 256_000
const catchUpWarmupMaxFiles = 1024

// One incremental attempt can reuse immutable OHLCV used for earlier days.
// Full relabel work is independently checkpointed and uses a fresh unit read.
type catchUpWarmups struct {
	files map[string][]Bar
	bars  int
}

func (w *catchUpWarmups) remember(path string, bars []Bar) {
	if w == nil || len(bars) == 0 {
		return
	}
	previous := len(w.files[path])
	if w.bars-previous+len(bars) > catchUpWarmupMaxBars || previous == 0 && len(w.files) == catchUpWarmupMaxFiles {
		clear(w.files)
		w.bars, previous = 0, 0
	}
	w.files[path] = bars
	w.bars += len(bars) - previous
}

// A ticker unit uses the same strict warmup and labeling arithmetic as the
// whole-day reader.
func (s *AIStrategy) labelCatchUpDaySelected(ctx context.Context, day time.Time, inputs map[string]string, selected string, warmups *catchUpWarmups) ([]LabeledBar, error) {
	day = forecastDate(day)
	var tickers []string
	if selected != "" {
		if !trainingTicker(selected) {
			return nil, fmt.Errorf("invalid selected relabel ticker")
		}
		tickers = []string{selected}
	} else {
		files, err := catchUpDayFiles(ctx, s.cfg, day)
		if err != nil {
			return nil, err
		}
		for _, name := range files {
			tickers = append(tickers, strings.TrimSuffix(name, ".txt"))
		}
	}
	var out []LabeledBar
	observations := 0
	for _, ticker := range tickers {
		// The warmup and anchor scans overlap within the same bounded ticker/day.
		// A successful read may represent a confirmed absence.
		barsByDay := make(map[time.Time][]Bar)
		read := func(date time.Time) ([]Bar, error) {
			if err := workCheck(ctx); err != nil {
				return nil, err
			}
			date = forecastDate(date)
			if bars, ok := barsByDay[date]; ok {
				return bars, nil
			}
			path := catchUpTickerPath(s.cfg, date, ticker)
			// Publication rechecks all hashes and absences against disk.
			// A target day always needs its own strict read.
			if date.Before(day) {
				if hash, observed := inputs[path]; observed && hash == "" {
					return nil, nil
				}
				if warmups != nil {
					if bars := warmups.files[path]; bars != nil {
						return bars, nil
					}
				}
			}
			bars, err := readCatchUpTicker(ctx, s.cfg, date, ticker, inputs)
			if err != nil {
				return nil, err
			}
			barsByDay[date] = bars
			warmups.remember(path, bars)
			return bars, nil
		}
		target, err := read(day)
		if err != nil {
			return nil, err
		}
		observations += len(target)
		var bars []Bar
		found := 0
		for i := 1; i <= 14 && found < labelCtxSessions; i++ {
			prior, err := read(day.AddDate(0, 0, -i))
			if err != nil {
				return nil, err
			}
			if len(prior) == 0 {
				continue
			}
			found++
			// Walk backwards, then sort the complete bounded context as before.
			bars = append(bars, prior...)
		}
		bars = append(bars, target...)
		sort.Slice(bars, func(i, j int) bool { return bars[i].Time.Before(bars[j].Time) })
		// Context features also use preceding-session closing anchors. Prime the
		// private recorder from the same strict receipt set, so makeRecords never
		// falls back to an unchecked, untracked dayFileLastClose read.
		for i, bar := range bars {
			if i > 0 && dayKeyOf(bar.Time) == dayKeyOf(bars[i-1].Time) {
				continue
			}
			key := ticker + "|" + bar.Time.In(mskZone).Format("2006-01-02")
			if _, exists := s.rec.sessAnchors[key]; exists {
				continue
			}
			var closes []float64
			for back := 1; back <= sessAnchorScanBack && len(closes) < 5; back++ {
				prior, err := read(forecastDate(bar.Time).AddDate(0, 0, -back))
				if err != nil {
					return nil, err
				}
				if len(prior) > 0 {
					closes = append(closes, prior[len(prior)-1].Close)
				}
			}
			var anchors [2]float64
			if len(closes) > 0 {
				anchors[0] = closes[0]
			}
			if len(closes) >= 5 {
				anchors[1] = closes[4]
			}
			s.rec.sessAnchors[key] = anchors
		}
		recs := s.makeRecordsWithContext(ctx, ticker, resampleBarsToMin(bars, s.cfg.AnalysisIntervalMin), s.stratSetVal)
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		var current []BarRecord
		for _, r := range recs {
			if dayKeyOf(r.Bar.Time) == dayKeyOf(day) {
				current = append(current, r)
			}
		}
		out = append(out, s.anl.TrainingBars(current)...)
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
	}
	if observations == 0 {
		return nil, errCatchUpEmptyRawDay
	}
	return out, nil
}

func verifyCatchUpInputs(ctx context.Context, root string, inputs map[string]string) (string, error) {
	receipt := map[string]string{}
	for path, expected := range inputs {
		if err := workCheck(ctx); err != nil {
			return "", err
		}
		raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			return "", fmt.Errorf("catch-up receipt path outside raw source")
		}
		receipt[filepath.ToSlash(rel)] = expected
		if expected == "" && os.IsNotExist(err) {
			continue
		}
		if err != nil || expected == "" || trainingHash(raw) != expected {
			return "", fmt.Errorf("catch-up raw source changed before publication")
		}
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return "", err
	}
	return trainingHash(raw), nil
}

// CatchUpClassifierContext publishes one classifier/data transaction. It does
// not claim that forecast or shape training completed. Those independent
// phases remain visible to the caller and must not be hidden by coverage flags.
// Total IO/work budgets and context propagation through all other model families
// are separate gates before re-enabling automatic startup catch-up.
func (s *AIStrategy) CatchUpClassifierContext(parent context.Context) *CatchUpReport {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return &CatchUpReport{Phase: "classifier", Error: err.Error()}
	}
	defer cancel()
	report, _ := s.runWorkerResearch(ctx, work, "classifier", func(ctx context.Context, report *CatchUpReport) error {
		*report = *s.catchUpClassifierThroughContext(ctx, nil)
		return workerReportError(ctx, report)
	})
	return report
}

// through is an explicitly requested EOD date, not proof of exchange closure.
// Background catch-up continues to exclude the current Moscow date.
func (s *AIStrategy) catchUpClassifierThroughContext(ctx context.Context, through *time.Time) *CatchUpReport {
	rep := &CatchUpReport{Phase: "classifier"}
	var stage *catchUpClassifierStage
	worked := false
	fail := func(err error) *CatchUpReport {
		if errors.Is(err, ErrWorkBudget) {
			if worked && !errors.Is(err, ErrHistoricalReadPending) {
				err = fmt.Errorf("%w (classifier): %v", ErrHistoricalReadPending, err)
			}
			rep.workError = err
		} else if stage != nil && !errors.Is(err, context.DeadlineExceeded) {
			s.catchUpClassifier = nil
		}
		rep.Error = err.Error()
		s.log(rep.Summary())
		return rep
	}
	if ctx == nil {
		return fail(fmt.Errorf("catch-up context required"))
	}
	if err := workCheck(ctx); err != nil {
		return fail(err)
	}
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return fail(err)
	}
	if !s.labelMu.TryLock() {
		return fail(fmt.Errorf("training relabel/catch-up already running"))
	}
	defer s.labelMu.Unlock()
	if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
		return fail(err)
	}
	if s.storageError != "" {
		s.mu.RUnlock()
		return fail(fmt.Errorf("training storage integrity failure is latched; explicit recovery required"))
	}
	previous := s.mdl
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		s.mu.RUnlock()
		return fail(err)
	}
	generation, names, priorFit := previous.generation, append([]string(nil), previous.names...), cloneFit(previous.fit)
	previous.mu.RUnlock()
	s.mu.RUnlock()
	batch, err := beginTrainingBatchContext(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	batch.requireCleanStorage = true
	if batch.base.Model != "" {
		raw, err := batch.base.modelContext(ctx)
		if err != nil {
			return fail(err)
		}
		stored := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
		if err := stored.loadModelBytes(raw); err != nil {
			return fail(err)
		}
		if priorFit == nil {
			priorFit = cloneFit(stored.fit)
		}
	}
	priorInputs, err := priorFit.readRawInputs(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	committedInputs := make(map[string]string, len(priorInputs))
	for rel, hash := range priorInputs {
		committedInputs[filepath.Join(s.cfg.BaseDir(), filepath.FromSlash(rel))] = hash
	}
	days, err := s.unlearnedRawDaysFromSnapshot(ctx, batch.base, time.Now())
	if err != nil {
		return fail(err)
	}
	observedAt := time.Now()
	scope := time.Time{}
	if through != nil {
		date := forecastDate(*through)
		if through.IsZero() || date.After(forecastDate(observedAt)) {
			return fail(fmt.Errorf("invalid EOD date"))
		}
		scope = date
		selected := days[:0]
		found := trainingDayCovered(batch.base, date)
		for _, d := range days {
			if !d.After(date) {
				selected = append(selected, d)
			}
			found = found || d.Equal(date)
		}
		days = selected
		if !found {
			// The strict reader below rejects a missing/empty day; it cannot
			// fabricate a completed session from an absent collection.
			days = append(days, date)
			sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })
		}
	}
	rep.PlannedDays = len(days)
	turnDays := len(days)
	if w := workState(ctx); w != nil {
		turnDays = min(turnDays, w.limits.MaxDays)
	}
	config, err := parameterConfigJSON(s.cfg)
	if err != nil {
		return fail(err)
	}
	configID := trainingHash(config)
	cfg := s.cfg.Clone()
	stage = s.catchUpClassifier
	if stage == nil || stage.base != batch.base.id || stage.config != configID || !stage.through.Equal(scope) ||
		stage.model != previous || stage.generation != generation {
		worker := &AIStrategy{cfg: cfg, rec: NewDataRecorder(cfg, s.log), anl: NewDayAnalyzer(cfg, nil, s.log), stratSetVal: strategy.NewSet(strategy.SetConfig{}), log: s.log}
		stage = &catchUpClassifierStage{
			base: batch.base.id, config: configID, through: scope, model: previous, generation: generation,
			worker: worker, files: copyTrainingFiles(batch.base), inputs: make(map[string]string, len(committedInputs)),
			warmups: catchUpWarmups{files: make(map[string][]Bar)}, verified: make(map[string]relabelFileStamp), limit: turnDays,
		}
		for path, hash := range committedInputs {
			stage.inputs[path] = hash
		}
		s.catchUpClassifier = stage
	}
	for i, day := range stage.days {
		if i >= len(days) || !day.date.Equal(days[i]) {
			return fail(fmt.Errorf("catch-up raw source date selection changed"))
		}
	}
	if stage.extend {
		stage.limit = min(len(days), stage.limit+turnDays)
		stage.extend = false
	}
	stage.limit = max(stage.limit, turnDays)
	picked := min(stage.limit, len(days))
	rep.RemainingDays = len(days) - picked
	days = days[:picked]
	if len(days) > 0 {
		rep.From, rep.To = days[0].Format("2006-01-02"), days[len(days)-1].Format("2006-01-02")
	}
	batch.files = stage.files
	if err := stage.verify(ctx, committedInputs, &worked); err != nil {
		if errors.Is(err, ErrWorkBudget) {
			return fail(err)
		}
		return fail(fmt.Errorf("classifier source continuity failed; controlled relabel required: %w", err))
	}
	if err := stage.label(ctx, batch, days, observedAt, through != nil, &worked); err != nil {
		return fail(err)
	}
	staged := &trainingSnapshot{cfg: cfg, trainingManifest: trainingManifest{Version: 1, Files: batch.files}}
	ds, err := loadTrainingDatasetContext(ctx, staged, time.Time{})
	if err != nil {
		return fail(err)
	}
	latest := latestLabelObservation(ds)
	ds = s.trimWindow(ds, latest)
	train, val := s.splitVal(ds, latest)
	expected, err := fitLineage(ctx, train)
	if err != nil {
		return fail(err)
	}
	needsTraining := len(train) > 0 && (len(days) > 0 || priorFit == nil || expected == nil || priorFit.Method != classifierTrainingMethod || priorFit.DatasetSHA256 != expected.DatasetSHA256)
	if len(days) == 0 && !needsTraining {
		if err := stage.checkVerified(ctx, committedInputs); err != nil {
			return fail(fmt.Errorf("classifier source continuity failed; controlled relabel required: %w", err))
		}
		if through == nil {
			s.catchUpClassifier = nil
		}
		rep.Phase = "no_classifier_work"
		return rep
	}
	if len(ds) > 0 && len(train) == 0 {
		if rep.RemainingDays > 0 {
			stage.extend = true
			return fail(fmt.Errorf("%w (no mature training observations in the current classifier batch)", ErrHistoricalReadPending))
		}
		return fail(fmt.Errorf("no mature training observations; labels/coverage not published"))
	}
	if err := stage.verify(ctx, stage.inputs, &worked); err != nil {
		if errors.Is(err, ErrWorkBudget) {
			return fail(err)
		}
		return fail(fmt.Errorf("catch-up raw source changed before publication: %w", err))
	}
	var candidate *TradingModel
	var evaluation *EvalResult
	if needsTraining {
		candidate, err = stage.fitCandidate(ctx, train, expected, names, &worked)
		if err != nil {
			return fail(err)
		}
	}
	rawInputs := make(map[string]string, len(stage.inputs))
	for path, hash := range stage.inputs {
		rel, err := filepath.Rel(cfg.BaseDir(), path)
		if err != nil {
			return fail(err)
		}
		rawInputs[filepath.ToSlash(rel)] = hash
	}
	if candidate != nil && candidate.fit != nil {
		if err := candidate.fit.bindRawInputs(ctx, cfg, rawInputs); err != nil {
			return fail(err)
		}
	}
	if candidate != nil && len(val) > 0 {
		evaluation, err = candidate.evaluateCandidateContext(ctx, val)
		if err != nil {
			return fail(err)
		}
	}

	receipt, err := json.Marshal(rawInputs)
	if err != nil {
		return fail(err)
	}
	if err := stage.checkCatalog(ctx); err != nil {
		return fail(err)
	}
	if err := stage.checkVerified(ctx, stage.inputs); err != nil {
		return fail(fmt.Errorf("classifier source continuity check failed: %w", err))
	}
	rep.RawSourceSHA256, rep.RawSourceFiles = trainingHash(receipt), len(rawInputs)
	batch.completedEOD = through != nil && len(days) > 0
	if err := s.publishTrainingContext(ctx, previous, generation, candidate, ds, batch); err != nil {
		return fail(err)
	}
	s.catchUpClassifier = nil
	rep.Days, rep.Labeled, rep.Published, rep.CatchUpDone = len(days), stage.points, true, true
	rep.ModelTrained = candidate != nil
	rep.Phase = "classifier_committed"
	if candidate != nil {
		rep.PendingPhases = []string{"forecast", "shapes"}
	}
	if evaluation != nil {
		s.ApplyTickerAccuracy(evaluation)
	}
	return rep
}
