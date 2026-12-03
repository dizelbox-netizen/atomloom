package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
)

type HistoricalArchiveRequest struct {
	Root     string
	Source   moex.CandleCaptureRequest
	Snapshot string
}

type HistoricalArchiveResult struct {
	StateID, RequestID, TrainingVersion, Phase string
	NativeRows, Days, Labeled                  int
	DataComplete                               bool
}

type archiveImportState struct {
	Schema, Storage, Configuration, Binary, RequestID string
	Request                                           HistoricalArchiveRequest
	Origin                                            relabelOrigin
	ParentState                                       string
	Base                                              string
	BaseFiles                                         map[string]string
	BaseModel                                         string
	BaseLegacy                                        bool
	Files, RawFiles                                   map[string]string
	Cursor                                            moex.CandleReplayCursor
	InPage                                            int
	PageHash                                          string
	Pending                                           []Bar
	Feature                                           []byte
	FeatureHash                                       string
	Rows, Days, Labeled                               int
	Phase                                             string
	CopyIndex                                         int
	Target                                            string
}

func archiveHoldPath(cfg Config) string {
	return filepath.Join(cfg.BaseDir(), "models", "historical-import", "active.json")
}
func archiveStaging(cfg Config, id string) Config {
	cfg.Storage.Path = filepath.Join(cfg.BaseDir(), "models", "historical-import", "staging", id)
	return cfg
}
func archiveStatePath(cfg Config, id string) string {
	return filepath.Join(cfg.BaseDir(), "models", "research-snapshots", id+".json")
}

func archiveRequestID(cfg Config, request HistoricalArchiveRequest) (string, error) {
	if !trainingDigest(request.Snapshot) || !trainingDigest(request.Source.Binding) || !trainingTicker(request.Source.Ticker) || request.Source.Interval < 1 || request.Source.Interval > 1440 || 1440%request.Source.Interval != 0 || request.Source.From.IsZero() || !request.Source.From.Before(request.Source.Through) || request.Source.Through.After(time.Now()) {
		return "", fmt.Errorf("invalid fixed historical archive request")
	}
	base, err := filepath.Abs(cfg.BaseDir())
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(request.Root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || path != request.Root {
		return "", fmt.Errorf("historical archive must be an absolute path within the research store")
	}
	if err := dailySafeDirectory(path); err != nil {
		return "", err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	return trainingHash(raw), nil
}

func archiveReadHold(ctx context.Context, cfg Config) (string, error) {
	raw, err := trainingReadContext(ctx, archiveHoldPath(cfg), 4096)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var hold struct{ Request string }
	if trainingJSON(raw, &hold) != nil || !trainingDigest(hold.Request) {
		return "", fmt.Errorf("historical import hold is invalid")
	}
	return hold.Request, nil
}

func archiveEnsureHold(ctx context.Context, cfg Config, id string) error {
	prior, err := archiveReadHold(ctx, cfg)
	if err != nil {
		return err
	}
	if prior != "" {
		if prior != id {
			return fmt.Errorf("different historical import is pending")
		}
		return nil
	}
	raw, _ := json.Marshal(struct{ Request string }{id})
	if err := dailySafeDirectory(filepath.Dir(archiveHoldPath(cfg))); err != nil {
		return err
	}
	return durablefile.Write(archiveHoldPath(cfg), raw, 0600)
}

func archiveClearHold(ctx context.Context, cfg Config, id string) error {
	prior, err := archiveReadHold(ctx, cfg)
	if err != nil {
		return err
	}
	if prior != id {
		return fmt.Errorf("historical import hold ownership changed")
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := os.Remove(archiveHoldPath(cfg)); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(archiveHoldPath(cfg)))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func archiveGuard(ctx context.Context, cfg Config, mode string) error {
	if mode == "import_archive" {
		return nil
	}
	id, err := archiveReadHold(ctx, cfg)
	if err != nil {
		return err
	}
	if id != "" {
		return fmt.Errorf("%w: historical archive import %s is pending", ErrDailyResearchReview, id)
	}
	return nil
}

func archiveCloneMap(input map[string]string) map[string]string {
	out := make(map[string]string, len(input))
	for k, v := range input {
		out[k] = v
	}
	return out
}
func archiveKeys(state *archiveImportState) []string {
	keys := make([]string, 0, len(state.Files)+len(state.RawFiles))
	for k := range state.Files {
		keys = append(keys, "label/"+k)
	}
	for k := range state.RawFiles {
		keys = append(keys, "raw/"+k)
	}
	sort.Strings(keys)
	return keys
}

func archiveJournalDay(state *archiveImportState, request HistoricalArchiveRequest) time.Time {
	if state == nil {
		return forecastDate(request.Source.From)
	}
	keys := archiveKeys(state)
	if state.Phase == "copy" && state.CopyIndex < len(keys) {
		key := strings.SplitN(keys[state.CopyIndex], "/", 2)[1]
		if len(key) > 10 {
			if day, err := time.ParseInLocation("2006/01/02", key[:10], mskZone); err == nil {
				return day
			}
		}
	}
	if len(state.Pending) > 0 {
		return forecastDate(state.Pending[len(state.Pending)-1].Time)
	}
	if !state.Cursor.Last.IsZero() {
		return forecastDate(state.Cursor.Last)
	}
	return forecastDate(request.Source.From)
}

func (s *AIStrategy) readArchiveState(parent context.Context, id string) (*archiveImportState, error) {
	if !trainingDigest(id) {
		return nil, fmt.Errorf("exact historical state receipt required")
	}
	ctx := withResearchCapture(parent, nil)
	policy, err := s.cfg.CatchUpWork.Effective()
	if err != nil {
		return nil, err
	}
	raw, err := trainingReadContext(ctx, archiveStatePath(s.cfg, id), trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	var state archiveImportState
	if trainingHash(raw) != id || trainingJSON(raw, &state) != nil || state.Schema != "historical-archive-state-v1" || state.Storage != rawStorageID(s.cfg) || state.Files == nil || state.RawFiles == nil || state.BaseFiles == nil || len(state.Pending) > policy.MaxPendingRows || len(state.Files)+len(state.RawFiles) > 100000 || state.Rows < 0 || state.Days < 0 || state.Labeled < 0 || state.InPage < 0 || state.CopyIndex < 0 {
		return nil, fmt.Errorf("historical archive state invalid")
	}
	configuration, err := s.ResearchConfigurationID()
	if err != nil || configuration != state.Configuration {
		return nil, fmt.Errorf("historical archive configuration changed")
	}
	binary, err := dailyBinaryIdentity(ctx)
	if err != nil || binary != state.Binary {
		return nil, fmt.Errorf("historical archive executable changed")
	}
	request, err := archiveRequestID(s.cfg, state.Request)
	if err != nil || request != state.RequestID {
		return nil, fmt.Errorf("historical archive request changed")
	}
	for _, files := range []map[string]string{state.Files, state.RawFiles, state.BaseFiles} {
		for k, v := range files {
			if !trainingKey(k) || !trainingDigest(v) {
				return nil, fmt.Errorf("invalid staged historical file")
			}
		}
	}
	if state.FeatureHash != "" {
		if _, err := NewHistoricalFeatureStream(s.cfg, state.Request.Source.Ticker, state.Feature, state.FeatureHash); err != nil {
			return nil, err
		}
	}
	if state.Phase != "read" && state.Phase != "copy" && state.Phase != "publish" && state.Phase != "complete" {
		return nil, fmt.Errorf("invalid historical archive phase")
	}
	if state.Days != len(state.RawFiles) || state.CopyIndex > len(archiveKeys(&state)) || state.InPage > 0 && !trainingDigest(state.PageHash) || state.Cursor.SnapshotID != "" && state.Cursor.SnapshotID != state.Request.Snapshot || state.Phase != "read" && (!state.Cursor.Complete || len(state.Pending) != 0) || state.Phase == "read" && state.Target != "" || (state.Phase == "publish" || state.Phase == "complete") && (!trainingDigest(state.Target) || state.CopyIndex != len(archiveKeys(&state))) {
		return nil, fmt.Errorf("historical archive phase/cursor inconsistency")
	}
	for i, bar := range state.Pending {
		if !validObservationBar(bar) || i > 0 && (!bar.Time.After(state.Pending[i-1].Time) || dayKeyOf(bar.Time) != dayKeyOf(state.Pending[0].Time)) {
			return nil, fmt.Errorf("historical pending day invalid")
		}
	}
	day, err := time.ParseInLocation("2006-01-02", state.Origin.Day, mskZone)
	if err != nil || state.Origin.Sequence < 1 || !trainingDigest(state.Origin.Start) {
		return nil, fmt.Errorf("invalid historical archive origin")
	}
	root := dailyJobRoot(s.cfg, day)
	view, err := readDailyJob(ctx, s.cfg, day, true)
	if err != nil || view == nil || view.head.Count < state.Origin.Sequence+1 {
		return nil, fmt.Errorf("historical terminal is not committed to the journal head: %w", err)
	}
	index, err := trainingReadContext(ctx, dailyJobIndex(root, state.Origin.Sequence), 128)
	if err != nil || string(index) != state.Origin.Start+"\n" {
		return nil, fmt.Errorf("historical archive producer not indexed")
	}
	start, err := readDailyJobObject(ctx, root, state.Origin.Start)
	if err != nil || start.Start == nil || start.Attempt != state.Origin.Attempt || start.Start.Mode != "import_archive" || start.Start.ConfigSHA256 != state.Configuration || start.Start.NamedBinarySHA256 != state.Binary {
		return nil, fmt.Errorf("historical archive producer binding invalid")
	}
	terminalID, err := trainingReadContext(ctx, dailyJobIndex(root, state.Origin.Sequence+1), 128)
	if err != nil {
		return nil, fmt.Errorf("historical archive invocation is unacknowledged: %w", err)
	}
	terminal, err := readDailyJobObject(ctx, root, strings.TrimSpace(string(terminalID)))
	if err != nil || terminal.End == nil || terminal.Kind != "terminal" || terminal.Attempt != state.Origin.Attempt || terminal.Parent != state.Origin.Start || terminal.End.WorkerMode != "import_archive" {
		return nil, fmt.Errorf("historical archive terminal binding invalid")
	}
	prefix, head, checkpoint, err := readResearchCheckpointContext(ctx, s.cfg, day, state.Origin.Attempt, state.Origin.Start)
	if err != nil || checkpoint != terminal.End.InputCheckpointSHA256 || head.Receipt != terminal.End.InputsSHA256 {
		return nil, fmt.Errorf("historical archive checkpoint closure invalid: %w", err)
	}
	ack := false
	for _, entry := range prefix.Entries {
		if entry.Path == "models/research-snapshots/"+id+".json" {
			for _, version := range entry.Versions {
				ack = ack || version.State == "read" && version.SHA256 == id
			}
		}
	}
	if !ack {
		return nil, fmt.Errorf("historical state was not acknowledged")
	}
	copy, err := trainingReadContext(ctx, researchInputObject(s.cfg, id), trainingMaxBytes)
	if err != nil || trainingHash(copy) != id {
		return nil, fmt.Errorf("historical state owned copy unavailable")
	}
	if state.Phase == "complete" && (terminal.End.Status != "completed" || !terminal.End.WorkflowComplete || !terminal.End.InputsComplete) {
		return nil, fmt.Errorf("historical completion was not acknowledged")
	}
	return &state, nil
}

func saveArchiveState(ctx context.Context, s *AIStrategy, state *archiveImportState) (string, error) {
	capture := researchCapture(ctx)
	if capture == nil {
		return "", fmt.Errorf("owned historical journal required")
	}
	capture.mu.Lock()
	w := capture.checkpoint
	if w == nil {
		capture.mu.Unlock()
		return "", fmt.Errorf("historical journal checkpoint absent")
	}
	origin := relabelOrigin{Day: w.head.Day, Attempt: w.head.Attempt, Start: w.head.Start}
	capture.mu.Unlock()
	day, err := time.ParseInLocation("2006-01-02", origin.Day, mskZone)
	if err != nil {
		return "", err
	}
	start, err := readDailyJobObject(ctx, dailyJobRoot(s.cfg, day), origin.Start)
	if err != nil || start.Start == nil || start.Start.Mode != "import_archive" {
		return "", fmt.Errorf("historical state owner missing")
	}
	origin.Sequence = start.Sequence
	state.Origin = origin
	raw, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	policy, err := s.cfg.CatchUpWork.Effective()
	if err != nil {
		return "", err
	}
	if int64(len(raw)) > policy.MaxPendingBytes {
		return "", ErrWorkBudget
	}
	owned, err := offlineInputContext(ctx, s.cfg, raw)
	if err != nil {
		return "", err
	}
	return trainingHash(owned), nil
}
