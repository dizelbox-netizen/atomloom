package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type historicalImportInput struct {
	Schema, Origin, Ticker, AfterDay string
	Source                           int
	AsOf                             time.Time
	Bars                             []Bar
}

// BackfillProgress binds one explicitly recorded committed prefix, never a
// trading authorization or proof of complete MOEX/session/feed coverage.
type BackfillProgress struct {
	Schema           string            `json:"schema"`
	Storage          string            `json:"storage"`
	SourceID         string            `json:"source_id"`
	Origin           relabelOrigin     `json:"origin"`
	Configuration    string            `json:"configuration"`
	Binary           string            `json:"binary"`
	Ticker           string            `json:"ticker"`
	Interval         int               `json:"interval"`
	AsOf             time.Time         `json:"as_of"`
	AfterDay         string            `json:"after_day"`
	NextAfterDay     string            `json:"next_after_day"`
	RemainingDays    int               `json:"remaining_days"`
	Labeled          int               `json:"labeled"`
	TrainingAfter    string            `json:"training_after"`
	TrainingManifest string            `json:"training_manifest"`
	RawOutputs       map[string]string `json:"raw_outputs"`
}

type BackfillProgressVerification struct {
	Progress                BackfillProgress `json:"progress"`
	ProgressVerified        bool             `json:"progress_verified"`
	InvocationCompleted     bool             `json:"invocation_completed"`
	CurrentTrainingVersion  string           `json:"current_training_version"`
	OriginalSuccessInferred bool             `json:"original_success_inferred"`
	ExecutionAuthorized     bool             `json:"execution_authorized"`
}

func BackfillSourceID(ticker string, bars []Bar, interval int, asOf time.Time) (string, error) {
	if !trainingTicker(ticker) || interval < 1 || asOf.IsZero() {
		return "", fmt.Errorf("invalid historical source identity")
	}
	raw, err := json.Marshal(historicalImportInput{"historical-import-input-v1", "caller_supplied_observations", ticker, "", interval, asOf, bars})
	if err != nil {
		return "", err
	}
	if len(raw) > trainingMaxBytes {
		return "", ErrWorkBudget
	}
	return trainingHash(raw), nil
}

func (s *AIStrategy) ResearchConfigurationID() (string, error) {
	if s == nil {
		return "", fmt.Errorf("research strategy required")
	}
	raw, err := parameterConfigJSON(s.cfg)
	if err != nil {
		return "", err
	}
	return trainingHash(raw), nil
}

func saveBackfillProgressContext(ctx context.Context, cfg Config, input historicalImportInput, out BackfillResult, outputs map[string]string) (string, error) {
	capture := researchCapture(ctx)
	if capture == nil {
		return "", fmt.Errorf("owned import checkpoint required")
	}
	capture.mu.Lock()
	w := capture.checkpoint
	if w == nil {
		capture.mu.Unlock()
		return "", fmt.Errorf("import checkpoint absent")
	}
	ref := relabelOrigin{w.head.Day, w.head.Attempt, w.head.Start, 0}
	capture.mu.Unlock()
	day, err := time.ParseInLocation("2006-01-02", ref.Day, mskZone)
	if err != nil {
		return "", err
	}
	start, err := readDailyJobObject(ctx, dailyJobRoot(cfg, day), ref.Start)
	if err != nil || start.Start == nil || start.Start.Mode != "import_backfill" || start.Attempt != ref.Attempt {
		return "", fmt.Errorf("import producer unavailable")
	}
	ref.Sequence = start.Sequence
	source, err := BackfillSourceID(input.Ticker, input.Bars, input.Source, input.AsOf)
	if err != nil {
		return "", err
	}
	view, err := readTrainingSnapshotContext(ctx, cfg)
	if err != nil {
		return "", err
	}
	if view.id != out.After {
		return "", fmt.Errorf("training view changed before import acknowledgement")
	}
	manifest, err := json.Marshal(view.trainingManifest)
	if err != nil {
		return "", err
	}
	manifestID, err := putTrainingBlobContext(ctx, cfg, manifest)
	if err != nil {
		return "", err
	}
	if _, err := trainingBlobContext(ctx, cfg, manifestID); err != nil {
		return "", err
	}
	p := BackfillProgress{Schema: "historical-import-progress-v1", Storage: rawStorageID(cfg), SourceID: source, Origin: ref, Configuration: start.Start.ConfigSHA256, Binary: start.Start.NamedBinarySHA256, Ticker: input.Ticker, Interval: input.Source, AsOf: input.AsOf, AfterDay: input.AfterDay, NextAfterDay: out.NextAfterDay, RemainingDays: out.RemainingDays, Labeled: out.Labeled, TrainingAfter: out.After, TrainingManifest: manifestID, RawOutputs: outputs}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	owned, err := offlineInputContext(ctx, cfg, raw)
	if err != nil {
		return "", err
	}
	return trainingHash(owned), nil
}

// Verify exact immutable provenance and the acknowledged output partitions.
// A crash prefix is visible without inventing a successful terminal; actual
// admission of subsequent work remains subject to the global review barrier.
func (s *AIStrategy) VerifyBackfillProgressContext(parent context.Context, id string) (out BackfillProgressVerification, cause error) {
	if s == nil || !trainingDigest(id) {
		return out, fmt.Errorf("exact import receipt SHA256 required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	ctx = withResearchCapture(ctx, nil)
	defer func() {
		if cause != nil {
			if err := workCheck(ctx); err != nil {
				cause = errors.Join(cause, err)
			}
		}
	}()
	raw, err := trainingReadContext(ctx, filepath.Join(s.cfg.BaseDir(), "models", "research-snapshots", id+".json"), trainingMaxBytes)
	if err != nil {
		return out, err
	}
	p := &out.Progress
	if trainingHash(raw) != id || trainingJSON(raw, p) != nil || p.Schema != "historical-import-progress-v1" || p.Storage != rawStorageID(s.cfg) || !trainingDigest(p.SourceID) || !dailyAttemptIdentity(p.Origin.Attempt) || !trainingDigest(p.Origin.Start) || p.Origin.Sequence < 1 || p.Origin.Sequence > dailyJobMaxEvents || !trainingTicker(p.Ticker) || p.RawOutputs == nil || p.RemainingDays < 0 || p.Labeled < 0 || p.Interval < 1 || p.AsOf.IsZero() || !trainingDigest(strings.TrimPrefix(p.TrainingAfter, "legacy:")) || !trainingDigest(p.TrainingManifest) {
		return out, fmt.Errorf("invalid import progress receipt")
	}
	config, err := s.ResearchConfigurationID()
	if err != nil || config != p.Configuration {
		return out, fmt.Errorf("import configuration changed")
	}
	binary, err := dailyBinaryIdentity(ctx)
	if err != nil || binary != p.Binary {
		return out, fmt.Errorf("import executable changed; new explicit research required")
	}
	day, err := time.ParseInLocation("2006-01-02", p.Origin.Day, mskZone)
	if err != nil || day.Format("2006-01-02") != p.Origin.Day {
		return out, fmt.Errorf("invalid import origin date")
	}
	view, err := readDailyJob(ctx, s.cfg, day, true)
	if err != nil || view == nil || p.Origin.Sequence > view.head.Count {
		return out, fmt.Errorf("import journal unavailable: %w", err)
	}
	index, err := trainingReadContext(ctx, dailyJobIndex(dailyJobRoot(s.cfg, day), p.Origin.Sequence), 128)
	if err != nil || string(index) != p.Origin.Start+"\n" {
		return out, fmt.Errorf("import producer is not indexed")
	}
	start, err := readDailyJobObject(ctx, dailyJobRoot(s.cfg, day), p.Origin.Start)
	if err != nil || start.Start == nil || start.Start.Mode != "import_backfill" || start.Attempt != p.Origin.Attempt || start.Start.ConfigSHA256 != p.Configuration || start.Start.NamedBinarySHA256 != p.Binary {
		return out, fmt.Errorf("import producer binding changed")
	}
	prefix, head, checkpoint, err := readResearchCheckpointContext(ctx, s.cfg, day, p.Origin.Attempt, p.Origin.Start)
	if err != nil {
		return out, err
	}
	if err := verifyResearchCopiesContext(ctx, s.cfg, prefix); err != nil {
		return out, err
	}
	ack, sourceSeen := false, false
	var sourceInput historicalImportInput
	for _, entry := range prefix.Entries {
		for _, ver := range entry.Versions {
			if ver.State != "read" {
				continue
			}
			if ver.SHA256 == id && entry.Path == "models/research-snapshots/"+id+".json" {
				ack = true
			}
			if !strings.HasPrefix(entry.Path, "models/research-snapshots/") {
				continue
			}
			data, err := trainingReadContext(ctx, researchInputObject(s.cfg, ver.SHA256), trainingMaxBytes)
			if err != nil {
				return out, err
			}
			var request historicalImportInput
			if trainingJSON(data, &request) == nil && request.Schema == "historical-import-input-v1" && request.Ticker == p.Ticker && request.Source == p.Interval && request.AsOf.Equal(p.AsOf) && request.AfterDay == p.AfterDay {
				digest, err := BackfillSourceID(request.Ticker, request.Bars, request.Source, request.AsOf)
				if err != nil {
					return out, err
				}
				if digest == p.SourceID {
					sourceSeen = true
					sourceInput = request
				}
			}
		}
	}
	if !ack || !sourceSeen {
		return out, fmt.Errorf("import progress/source were not acknowledged")
	}
	if p.Origin.Sequence < view.head.Count {
		next, err := trainingReadContext(ctx, dailyJobIndex(dailyJobRoot(s.cfg, day), p.Origin.Sequence+1), 128)
		if err != nil {
			return out, err
		}
		event, err := readDailyJobObject(ctx, dailyJobRoot(s.cfg, day), strings.TrimSpace(string(next)))
		if err != nil {
			return out, err
		}
		if event.Kind == "terminal" {
			if event.Attempt != p.Origin.Attempt || event.End.InputCheckpointSHA256 != checkpoint || event.End.InputsSHA256 != head.Receipt || !event.End.InputsComplete || event.End.WorkerMode != "import_backfill" {
				return out, fmt.Errorf("import terminal/checkpoint mismatch")
			}
			out.InvocationCompleted = event.End.Status == "completed" && event.End.WorkflowComplete
		}
	}
	if p.NextAfterDay == "" || p.NextAfterDay < p.AfterDay {
		return out, fmt.Errorf("invalid acknowledged import cursor")
	}
	nextDate, err := time.ParseInLocation("2006-01-02", p.NextAfterDay, mskZone)
	if err != nil || nextDate.Format("2006-01-02") != p.NextAfterDay {
		return out, fmt.Errorf("invalid import date")
	}
	closed, _, err := ResampleClosed(sourceInput.Bars, p.Interval, p.Interval, p.AsOf)
	if err != nil {
		return out, err
	}
	daySet := map[string]bool{}
	expectedRaw := map[string]string{}
	contents := map[string]*strings.Builder{}
	for _, row := range rawObservations(p.Ticker, closed) {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return out, err
		}
		date := row.Bar.Time.In(mskZone).Format("2006-01-02")
		daySet[date] = true
		if date > p.AfterDay && date <= p.NextAfterDay {
			path := "raw/" + strings.ReplaceAll(date, "-", "/") + "/" + p.Ticker + ".txt"
			if contents[path] == nil {
				contents[path] = &strings.Builder{}
			}
			contents[path].WriteString(encodeLine(row))
		}
	}
	remaining := 0
	for date := range daySet {
		if date > p.NextAfterDay {
			remaining++
		}
	}
	if !daySet[p.NextAfterDay] || p.AfterDay != "" && !daySet[p.AfterDay] || remaining != p.RemainingDays {
		return out, fmt.Errorf("import cursor differs from the acknowledged source")
	}
	for path, data := range contents {
		expectedRaw[path] = trainingHash([]byte(data.String()))
	}
	if len(expectedRaw) != len(p.RawOutputs) {
		return out, fmt.Errorf("import output partition count changed")
	}
	for path, digest := range p.RawOutputs {
		rel := strings.TrimPrefix(path, "raw/")
		if !strings.HasPrefix(path, "raw/") || !trainingKey(rel) || filepath.Base(rel) != p.Ticker+".txt" || !trainingDigest(digest) || expectedRaw[path] != digest {
			return out, fmt.Errorf("invalid import raw output reference")
		}
		data, err := trainingReadContext(ctx, filepath.Join(s.cfg.BaseDir(), filepath.FromSlash(path)), trainingMaxBytes)
		if err != nil || trainingHash(data) != digest {
			return out, fmt.Errorf("acknowledged raw partition changed: %s", path)
		}
	}
	current, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil {
		return out, err
	}
	data, err := trainingBlobContext(ctx, s.cfg, p.TrainingManifest)
	if err != nil {
		return out, err
	}
	var saved trainingManifest
	if trainingJSON(data, &saved) != nil || saved.Version != 1 || saved.Files == nil {
		return out, fmt.Errorf("invalid acknowledged training manifest")
	}
	// Later tickers may extend the dataset. They cannot erase or alter an
	// acknowledged partition, nor turn missing data into completion by filename.
	for path := range p.RawOutputs {
		key := strings.TrimPrefix(path, "raw/")
		if saved.Files[key] != current.Files[key] {
			return out, fmt.Errorf("acknowledged labeled partition changed: %s", key)
		}
		if digest := current.Files[key]; digest != "" {
			if _, err := current.fileContext(ctx, key); err != nil {
				return out, err
			}
		}
	}
	out.ProgressVerified, out.CurrentTrainingVersion = true, current.id
	return out, workCheck(ctx)
}
