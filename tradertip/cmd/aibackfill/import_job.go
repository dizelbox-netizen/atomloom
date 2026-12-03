package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
	"tradertip/internal/strictjson"
)

const importFileBytes = 64 << 20

type candleSource interface {
	Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)
}

type boundedCandleSource interface {
	CaptureCandles(context.Context, string, moex.CandleCaptureRequest, moex.CandleLimits) (moex.CandleCapture, error)
}

func importCandles(ctx context.Context, cfg aistrat.Config, j *importJob, ticker string, client candleSource) ([]moex.Candle, string, error) {
	policy, err := cfg.CatchUpWork.Effective()
	if err != nil {
		return nil, "", err
	}
	limits := moex.CandleLimits{MaxRows: policy.MaxRows, MaxBytes: policy.MaxInputBytes, MaxRequests: policy.MaxInputFiles}
	bounded, err := moex.WithCandleLimits(ctx, limits)
	if err != nil {
		return nil, "", err
	}
	bounded, cancel := context.WithTimeout(bounded, time.Duration(policy.TimeoutSeconds)*time.Second)
	defer cancel()
	if acquisition, ok := client.(boundedCandleSource); ok {
		request := moex.CandleCaptureRequest{Binding: j.id, Ticker: ticker, Interval: j.plan.Interval, From: j.plan.From, Through: j.plan.AsOf}
		root := filepath.Join(j.root, "jobs", j.id, "acquisition", ticker)
		out, err := acquisition.CaptureCandles(bounded, root, request, limits)
		if err != nil {
			if errors.Is(err, moex.ErrCandleBudget) {
				err = errors.Join(aistrat.ErrWorkBudget, err)
			}
			return nil, "", err
		}
		if !out.Complete {
			return nil, "", fmt.Errorf("historical candle acquisition incomplete")
		}
		// Acquisition and replay are separate bounded phases. The old importer
		// still needs a complete slice; large captures remain on disk when the
		// replay allowance is insufficient, never silently truncated or trained.
		replay, stop := context.WithTimeout(ctx, time.Duration(policy.TimeoutSeconds)*time.Second)
		defer stop()
		candles, loaded, err := moex.LoadCapturedCandles(replay, root, request, limits)
		if errors.Is(err, moex.ErrCandleBudget) {
			err = errors.Join(aistrat.ErrWorkBudget, err)
		}
		if err == nil && loaded.SnapshotID != out.SnapshotID {
			return nil, "", fmt.Errorf("candle capture changed between acquisition and replay")
		}
		return candles, loaded.SnapshotID, err
	}
	candles, err := client.Candles(bounded, ticker, j.plan.Interval, j.plan.From, j.plan.AsOf)
	if err == nil && len(candles) > policy.MaxRows {
		return nil, "", aistrat.ErrWorkBudget
	}
	if errors.Is(err, moex.ErrCandleBudget) {
		err = errors.Join(aistrat.ErrWorkBudget, err)
	}
	return candles, "", err
}

type importPlan struct {
	Schema             string
	Configuration      string
	Tickers            []string
	Interval, DaysBack int
	From, AsOf         time.Time
}
type importEvent struct {
	Sequence                                      int
	Previous, Plan, Kind, Ticker, Source, Receipt string
	Complete                                      bool
}
type savedImport struct {
	Schema, Ticker      string
	ObservationScope    string
	Interval            int
	From, AsOf          time.Time
	ObservedAt          time.Time
	InputCandles        int
	Bars                []aistrat.Bar
	AcquisitionSnapshot string `json:"AcquisitionSnapshot,omitempty"`
}
type importJob struct {
	root, id string
	plan     importPlan
	events   []importEvent
	last     string
}
type importBatchResult struct {
	JobID                                 string
	Requested, Completed, LabeledAttempts int
	DataComplete                          bool
	TrainingVersion                       string
}

func importHash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func importDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && strings.ToLower(s) == s
}
func importSafeDir(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		st, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return fmt.Errorf("import directory contains a link or non-directory")
		}
		if filepath.Dir(path) == path {
			return nil
		}
		path = filepath.Dir(path)
	}
}
func importRead(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := importSafeDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > importFileBytes {
		return nil, fmt.Errorf("invalid import file or byte limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("import file identity changed")
	}
	raw, err := io.ReadAll(io.LimitReader(f, importFileBytes+1))
	if err != nil {
		return nil, err
	}
	end, e := f.Stat()
	named, n := os.Lstat(path)
	if e != nil || n != nil || !os.SameFile(st, named) || !end.ModTime().Equal(st.ModTime()) || end.Size() != st.Size() || int64(len(raw)) != st.Size() {
		return nil, fmt.Errorf("import file changed during read")
	}
	return raw, ctx.Err()
}
func importDecode(raw []byte, out any) error {
	if err := strictjson.Check(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	return nil
}
func importNewFile(ctx context.Context, path string, raw []byte) error {
	if len(raw) > importFileBytes {
		return aistrat.ErrWorkBudget
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := importSafeDir(filepath.Dir(path)); err != nil {
		return err
	}
	prior, err := importRead(ctx, path)
	if err == nil {
		if bytes.Equal(prior, raw) {
			return nil
		}
		return fmt.Errorf("immutable import file already differs")
	}
	if !os.IsNotExist(err) {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}
func importTickers(tickers []string) ([]string, error) {
	out := append([]string(nil), tickers...)
	sort.Strings(out)
	for i, t := range out {
		if t == "" || len(t) > 32 || i > 0 && out[i-1] == t {
			return nil, fmt.Errorf("invalid or duplicate requested ticker")
		}
		for _, r := range t {
			if r != '_' && r != '-' && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
				return nil, fmt.Errorf("invalid requested ticker")
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty import universe")
	}
	return out, nil
}

// The caller holds one local job lock. Progress events are single immutable
// atomic files; no multi-file mutable cursor/index transaction is inferred.
func openImportJob(ctx context.Context, root string, configuration string, tickers []string, interval, days int, resume bool, now time.Time) (*importJob, error) {
	universe, err := importTickers(tickers)
	if err != nil {
		return nil, err
	}
	if !importDigest(configuration) || interval < 1 || interval > 1440 || 1440%interval != 0 || days < 1 || now.IsZero() {
		return nil, fmt.Errorf("invalid import plan")
	}
	current, err := importRead(ctx, filepath.Join(root, "current.json"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if resume && os.IsNotExist(err) {
		entries, readErr := os.ReadDir(filepath.Join(root, "jobs"))
		if readErr != nil && !os.IsNotExist(readErr) {
			return nil, readErr
		}
		if len(entries) > 0 {
			return nil, fmt.Errorf("saved import plan pointer is missing; explicit new research required")
		}
	}
	job := &importJob{root: root}
	if resume && err == nil {
		var pointer struct{ Plan string }
		if importDecode(current, &pointer) != nil || !importDigest(pointer.Plan) {
			return nil, fmt.Errorf("invalid import plan pointer")
		}
		job.id = pointer.Plan
		raw, err := importRead(ctx, filepath.Join(root, "jobs", job.id, "plan.json"))
		if err != nil {
			return nil, err
		}
		if importHash(raw) != job.id || importDecode(raw, &job.plan) != nil {
			return nil, fmt.Errorf("import plan content changed")
		}
		if job.plan.Schema != "historical-cli-plan-v1" || job.plan.Configuration != configuration || job.plan.Interval != interval || job.plan.DaysBack != days || strings.Join(job.plan.Tickers, ",") != strings.Join(universe, ",") || !job.plan.From.Before(job.plan.AsOf) || job.plan.AsOf.After(now) {
			return nil, fmt.Errorf("resume request differs from its fixed import plan")
		}
	} else {
		asOf := now.UTC()
		from := asOf.AddDate(0, 0, -days-4).Truncate(24 * time.Hour)
		job.plan = importPlan{"historical-cli-plan-v1", configuration, universe, interval, days, from, asOf}
		raw, err := json.Marshal(job.plan)
		if err != nil {
			return nil, err
		}
		job.id = importHash(raw)
		if err := importNewFile(ctx, filepath.Join(root, "jobs", job.id, "plan.json"), raw); err != nil {
			return nil, err
		}
		pointer, _ := json.Marshal(struct{ Plan string }{job.id})
		if err := durablefile.Write(filepath.Join(root, "current.json"), pointer, 0600); err != nil {
			return nil, err
		}
	}
	if err := job.readEvents(ctx); err != nil {
		return nil, err
	}
	return job, nil
}
func (j *importJob) eventRoot() string { return filepath.Join(j.root, "jobs", j.id, "events") }
func (j *importJob) readEvents(ctx context.Context) error {
	root := j.eventRoot()
	if err := importSafeDir(root); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.HasPrefix(e.Name(), ".checkpoint-") && e.Type().IsRegular() {
			continue
		} // retained uncommitted durablefile temporary
		if !e.Type().IsRegular() || e.Name() != fmt.Sprintf("%06d.json", len(j.events)+1) || len(j.events) >= 100000 {
			return fmt.Errorf("invalid or incomplete import event sequence")
		}
		raw, err := importRead(ctx, filepath.Join(root, e.Name()))
		if err != nil {
			return err
		}
		var v importEvent
		sourceKind, progressKind := false, false
		if importDecode(raw, &v) == nil {
			sourceKind = v.Kind == "source" || v.Kind == "archive_source"
			progressKind = v.Kind == "progress" || v.Kind == "archive_progress"
		}
		if v.Sequence != len(j.events)+1 || v.Previous != j.last || v.Plan != j.id || !sourceKind && !progressKind || !importDigest(v.Source) || progressKind && !importDigest(v.Receipt) || sourceKind && (v.Receipt != "" || v.Complete) {
			return fmt.Errorf("invalid import event binding")
		}
		found := false
		for _, tk := range j.plan.Tickers {
			found = found || tk == v.Ticker
		}
		if !found {
			return fmt.Errorf("unrequested import ticker")
		}
		j.events = append(j.events, v)
		j.last = importHash(raw)
	}
	return nil
}
func (j *importJob) append(ctx context.Context, v importEvent) error {
	v.Sequence, v.Previous, v.Plan = len(j.events)+1, j.last, j.id
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	path := filepath.Join(j.eventRoot(), fmt.Sprintf("%06d.json", v.Sequence))
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("import event already occupied or unavailable")
	}
	if err := importNewFile(ctx, path, raw); err != nil {
		return err
	}
	j.events = append(j.events, v)
	j.last = importHash(raw)
	return nil
}
func (j *importJob) sourcePath(id string) string {
	return filepath.Join(j.root, "jobs", j.id, "sources", id+".json")
}
func (j *importJob) loadSource(ctx context.Context, id, ticker string) (savedImport, error) {
	var s savedImport
	raw, err := importRead(ctx, j.sourcePath(id))
	if err != nil {
		return s, err
	}
	if importHash(raw) != id || importDecode(raw, &s) != nil || s.Schema != "historical-cli-source-v1" || s.ObservationScope != "caller_candle_source_observation_not_PIT" || s.ObservedAt.IsZero() || s.ObservedAt.After(time.Now()) || s.InputCandles < len(s.Bars) || s.Ticker != ticker || s.Interval != j.plan.Interval || !s.From.Equal(j.plan.From) || !s.AsOf.Equal(j.plan.AsOf) || len(s.Bars) == 0 || s.AcquisitionSnapshot != "" && !importDigest(s.AcquisitionSnapshot) {
		return s, fmt.Errorf("saved import source changed")
	}
	return s, nil
}

func runImportJob(ctx context.Context, cfg aistrat.Config, ai *aistrat.AIStrategy, j *importJob, client candleSource, notice func(string)) (out importBatchResult, cause error) {
	out.JobID, out.Requested = j.id, len(j.plan.Tickers)
	if notice == nil {
		notice = func(string) {}
	}
	for _, ticker := range j.plan.Tickers {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		stream, err := streamImportKind(j, ticker, client)
		if err != nil {
			return out, err
		}
		if stream {
			version, labeled, err := runStreamTicker(ctx, cfg, ai, j, ticker, client, notice)
			if err != nil {
				return out, err
			}
			out.Completed++
			out.LabeledAttempts += labeled
			out.TrainingVersion = version
			continue
		}
		sourceID, after, complete := "", "", false
		for _, event := range j.events {
			if event.Ticker == ticker && event.Kind == "source" {
				if sourceID != "" {
					return out, fmt.Errorf("multiple source versions for ticker")
				}
				sourceID = event.Source
			}
		}
		if sourceID == "" {
			if client == nil {
				return out, fmt.Errorf("historical candle source unavailable")
			}
			candles, acquisitionSnapshot, err := importCandles(ctx, cfg, j, ticker, client)
			if err != nil {
				return out, fmt.Errorf("%s download incomplete: %w", ticker, err)
			}
			if len(candles) == 0 {
				return out, fmt.Errorf("%s has no observed history; completeness is unproven", ticker)
			}
			bars := make([]aistrat.Bar, 0, len(candles))
			for _, c := range candles {
				if c.Begin.IsZero() {
					return out, fmt.Errorf("download returned a candle without time")
				}
				// ISS bounds are calendar dates. A resumed download may include
				// later observations on the same date; they are unavailable to
				// this fixed plan and must not enter its source snapshot.
				if c.Begin.Before(j.plan.From) || c.Begin.After(j.plan.AsOf) {
					continue
				}
				bars = append(bars, aistrat.Bar{Time: c.Begin, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)})
			}
			closed, _, err := aistrat.ResampleClosed(bars, j.plan.Interval, j.plan.Interval, j.plan.AsOf)
			if err != nil {
				return out, err
			}
			if len(closed) == 0 {
				return out, fmt.Errorf("%s has no closed source bars", ticker)
			}
			raw, err := json.Marshal(savedImport{Schema: "historical-cli-source-v1", Ticker: ticker, ObservationScope: "caller_candle_source_observation_not_PIT", Interval: j.plan.Interval, From: j.plan.From, AsOf: j.plan.AsOf, ObservedAt: time.Now().UTC(), InputCandles: len(candles), Bars: closed, AcquisitionSnapshot: acquisitionSnapshot})
			if err != nil {
				return out, err
			}
			sourceID = importHash(raw)
			if err := importNewFile(ctx, j.sourcePath(sourceID), raw); err != nil {
				return out, err
			}
			if err := j.append(ctx, importEvent{Kind: "source", Ticker: ticker, Source: sourceID}); err != nil {
				return out, err
			}
			notice("import source committed ticker=" + ticker)
		}
		source, err := j.loadSource(ctx, sourceID, ticker)
		if err != nil {
			return out, err
		}
		inputID, err := aistrat.BackfillSourceID(ticker, source.Bars, source.Interval, source.AsOf)
		if err != nil {
			return out, err
		}
		for _, event := range j.events {
			if event.Ticker == ticker && event.Kind == "progress" {
				if event.Source != sourceID || complete {
					return out, fmt.Errorf("import continuation source or terminal sequence changed")
				}
				verified, err := ai.VerifyBackfillProgressContext(ctx, event.Receipt)
				if err != nil {
					return out, err
				}
				p := verified.Progress
				if !verified.ProgressVerified || p.SourceID != inputID || p.AfterDay != after || p.NextAfterDay < after || event.Complete && (!verified.InvocationCompleted || p.RemainingDays != 0) {
					return out, fmt.Errorf("persisted import cursor lacks its exact source/result binding")
				}
				after, complete = p.NextAfterDay, event.Complete
				out.TrainingVersion = verified.CurrentTrainingVersion
			}
		}
		if !complete {
			days := map[string]bool{}
			for _, b := range source.Bars {
				days[b.Time.In(time.FixedZone("MSK", 10800)).Format("2006-01-02")] = true
			}
			for calls := 0; !complete && calls < len(days)+2; calls++ {
				result, err := ai.BackfillTickerRangeContext(ctx, ticker, source.Bars, source.Interval, source.AsOf, after)
				if result.ReceiptID == "" {
					if err != nil {
						return out, err
					}
					return out, fmt.Errorf("import returned no durable progress receipt")
				}
				verified, verifyErr := ai.VerifyBackfillProgressContext(ctx, result.ReceiptID)
				if verifyErr != nil {
					return out, verifyErr
				}
				p := verified.Progress
				if !verified.ProgressVerified || p.SourceID != inputID || p.AfterDay != after || p.NextAfterDay < after {
					return out, fmt.Errorf("import progress differs from fixed source")
				}
				complete = err == nil && verified.InvocationCompleted && p.RemainingDays == 0
				if !complete && p.NextAfterDay <= after {
					if err != nil {
						return out, err
					}
					return out, fmt.Errorf("incomplete import made no acknowledged progress")
				}
				if saveErr := j.append(ctx, importEvent{Kind: "progress", Ticker: ticker, Source: sourceID, Receipt: result.ReceiptID, Complete: complete}); saveErr != nil {
					return out, saveErr
				}
				after = p.NextAfterDay
				out.LabeledAttempts += p.Labeled
				out.TrainingVersion = verified.CurrentTrainingVersion
				notice("import progress committed ticker=" + ticker + " day=" + after)
				if err != nil && !errors.Is(err, aistrat.ErrWorkBudget) {
					return out, err
				}
			}
		}
		if !complete {
			return out, fmt.Errorf("finite import continuation budget exhausted")
		}
		out.Completed++
	}
	out.DataComplete = out.Completed == out.Requested && out.TrainingVersion != ""
	return out, nil
}
