package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"tradertip/internal/durablefile"
)

type relabelOrigin struct {
	Day      string `json:"day"`
	Attempt  string `json:"attempt"`
	Start    string `json:"start"`
	Sequence int    `json:"sequence"`
}

type fullRelabelStage struct {
	IntentVersion int                  `json:"intent_version,omitempty"`
	PreviousHead  *relabelStageHead    `json:"previous_head,omitempty"`
	Schema        string               `json:"schema"`
	Storage       string               `json:"storage"`
	Base          string               `json:"base"`
	BaseModel     string               `json:"base_model"`
	Config        string               `json:"config"`
	Binary        string               `json:"binary"`
	Names         []string             `json:"names"`
	AsOf          time.Time            `json:"as_of"`
	Days          []string             `json:"days"`
	Catalog       map[string][]string  `json:"catalog,omitempty"`
	CatalogID     string               `json:"catalog_id,omitempty"`
	Done          int                  `json:"done"`
	NextTicker    int                  `json:"next_ticker,omitempty"`
	Points        int                  `json:"points"`
	Files         map[string]string    `json:"files"`
	FitRows       map[string]string    `json:"fit_rows"`
	Inputs        map[string]string    `json:"inputs"`
	History       map[string]string    `json:"history,omitempty"`
	ReadyModel    string               `json:"ready_model,omitempty"`
	FinalPrepared bool                 `json:"final_prepared,omitempty"`
	Verification  *relabelVerification `json:"verification,omitempty"`
	Ready         bool                 `json:"ready"`
	Origin        relabelOrigin        `json:"origin"`
}

const fullRelabelCatalogStage = "full-relabel-stage-v3"
const fullRelabelMonthlyStage = "full-relabel-stage-v4"

type relabelStageHead struct {
	Version      int           `json:"version"`
	Storage      string        `json:"storage"`
	Sequence     int           `json:"sequence"`
	LegacyCount  int           `json:"legacy_count,omitempty"`
	Stage        string        `json:"stage"`
	Origin       relabelOrigin `json:"origin"`
	ReadSequence int           `json:"read_sequence"`
	ReadSHA256   string        `json:"read_sha256"`
}

func relabelStageRoot(cfg Config) string {
	return filepath.Join(cfg.BaseDir(), "models", "relabel-staging")
}

func relabelCurrentOrigin(ctx context.Context, cfg Config) (relabelOrigin, *dailyJobStart, error) {
	capture := researchCapture(ctx)
	if capture == nil {
		return relabelOrigin{}, nil, fmt.Errorf("relabel staging requires research ownership")
	}
	capture.mu.Lock()
	w := capture.checkpoint
	if w == nil {
		capture.mu.Unlock()
		return relabelOrigin{}, nil, fmt.Errorf("relabel checkpoint absent")
	}
	day, attempt, id := w.head.Day, w.head.Attempt, w.head.Start
	capture.mu.Unlock()
	date, err := time.ParseInLocation("2006-01-02", day, mskZone)
	if err != nil {
		return relabelOrigin{}, nil, err
	}
	event, err := readDailyJobObject(ctx, dailyJobRoot(cfg, date), id)
	if err != nil || event.Start == nil || event.Start.Mode != "full_relabel" || event.Attempt != attempt {
		return relabelOrigin{}, nil, fmt.Errorf("relabel journal origin unavailable")
	}
	return relabelOrigin{day, attempt, id, event.Sequence}, event.Start, nil
}

func validRelabelStage(cfg Config, s *fullRelabelStage) bool {
	if s.IntentVersion != 0 && s.IntentVersion != 1 || s.IntentVersion == 0 && s.PreviousHead != nil || s.PreviousHead != nil && (!validRelabelHead(*s.PreviousHead) || s.PreviousHead.Storage != rawStorageID(cfg)) {
		return false
	}
	validIdentity := trainingDigest(s.Base) || strings.HasPrefix(s.Base, "legacy:") && trainingDigest(strings.TrimPrefix(s.Base, "legacy:"))
	if s.Storage != rawStorageID(cfg) || !validIdentity || s.BaseModel != "" && !trainingDigest(s.BaseModel) || !trainingDigest(s.Config) || !trainingDigest(s.Binary) || s.AsOf.IsZero() || s.AsOf.After(time.Now()) || len(s.Days) == 0 || len(s.Days) > 100000 || s.Done < 0 || s.Done > len(s.Days) || s.Points < 0 || s.Catalog == nil || len(s.Catalog) != len(s.Days) || s.FitRows == nil || (s.Ready || s.FinalPrepared) && s.Done != len(s.Days) || s.ReadyModel != "" && (!s.Ready || !trainingDigest(s.ReadyModel)) {
		return false
	}
	switch s.Schema {
	case "full-relabel-stage-v1", "full-relabel-stage-v2":
		if s.CatalogID != "" || !validRelabelCatalog(s) {
			return false
		}
	case fullRelabelCatalogStage, fullRelabelMonthlyStage:
		// This catalog has already been validated at discovery or loading.
		if s.IntentVersion != 1 || !trainingDigest(s.CatalogID) {
			return false
		}
	default:
		return false
	}
	if s.Schema == fullRelabelMonthlyStage {
		if s.Files != nil || s.Inputs != nil || len(s.History) == 0 {
			return false
		}
		for month, id := range s.History {
			date, err := time.Parse("2006/01", month)
			if err != nil || date.Format("2006/01") != month || !trainingDigest(id) {
				return false
			}
		}
	} else if s.Files == nil || s.Inputs == nil || len(s.Files) > 100000 || len(s.Inputs) > 100000 || s.History != nil {
		return false
	}
	if s.NextTicker < 0 || s.Done == len(s.Days) && s.NextTicker != 0 || s.Done < len(s.Days) && s.NextTicker >= len(s.Catalog[s.Days[s.Done]]) || s.Schema == "full-relabel-stage-v1" && s.NextTicker != 0 {
		return false
	}
	if s.Verification != nil && (s.Done != len(s.Days) || !s.Verification.valid() ||
		s.Ready && s.Verification.Verified != s.Verification.Total) {
		return false
	}
	for key, id := range s.FitRows {
		date, err := time.ParseInLocation("2006-01-02", key, mskZone)
		if err != nil || date.Format("2006-01-02") != key || !trainingDigest(id) {
			return false
		}
	}
	for key, id := range s.Files {
		if !trainingKey(key) || !trainingDigest(id) {
			return false
		}
	}
	for key, id := range s.Inputs {
		if !strings.HasPrefix(key, "raw/") || !trainingKey(strings.TrimPrefix(key, "raw/")) || id != "" && !trainingDigest(id) {
			return false
		}
	}
	return true
}

func validRelabelCatalog(s *fullRelabelStage) bool {
	if len(s.Catalog) != len(s.Days) {
		return false
	}
	asOf := forecastDate(s.AsOf)
	for i, key := range s.Days {
		day, err := time.ParseInLocation(time.DateOnly, key, mskZone)
		names := s.Catalog[key]
		if err != nil || day.Format(time.DateOnly) != key || i > 0 && s.Days[i-1] >= key || day.After(asOf) || len(names) == 0 {
			return false
		}
		for j, name := range names {
			if !strings.HasSuffix(name, ".txt") || !trainingTicker(strings.TrimSuffix(name, ".txt")) || j > 0 && names[j-1] >= name {
				return false
			}
		}
	}
	return true
}

func loadRelabelStageContext(ctx context.Context, cfg Config, id string) (*fullRelabelStage, error) {
	raw, err := trainingBlobContext(ctx, cfg, id)
	if err != nil {
		return nil, err
	}
	var stage fullRelabelStage
	if trainingJSON(raw, &stage) != nil {
		return nil, fmt.Errorf("invalid relabel stage")
	}
	if stage.Schema == fullRelabelCatalogStage || stage.Schema == fullRelabelMonthlyStage {
		if stage.Catalog != nil || !trainingDigest(stage.CatalogID) {
			return nil, fmt.Errorf("invalid relabel catalog reference")
		}
		raw, err := trainingBlobContext(ctx, cfg, stage.CatalogID)
		if err != nil {
			return nil, fmt.Errorf("relabel catalog unavailable: %w", err)
		}
		if trainingJSON(raw, &stage.Catalog) != nil || !validRelabelCatalog(&stage) {
			return nil, fmt.Errorf("invalid relabel catalog")
		}
	}
	if !validRelabelStage(cfg, &stage) {
		return nil, fmt.Errorf("invalid relabel stage")
	}
	return &stage, nil
}

// The current pointer is an index, never independent authority. Its exact stage
// bytes must have been acknowledged by the referenced journal/checkpoint before
// the pointer was written. No raw archive or complete old receipt is rescanned.
func verifyRelabelStageAnchor(ctx context.Context, cfg Config, h relabelStageHead, s *fullRelabelStage) error {
	if !validRelabelHead(h) || h.Storage != rawStorageID(cfg) || h.Origin != s.Origin || h.Version != 1 && !validRelabelIntent(h, s) {
		return fmt.Errorf("invalid relabel stage head")
	}
	day, err := time.ParseInLocation("2006-01-02", h.Origin.Day, mskZone)
	if err != nil || day.Format("2006-01-02") != h.Origin.Day || !dailyAttemptIdentity(h.Origin.Attempt) || !trainingDigest(h.Origin.Start) {
		return fmt.Errorf("invalid relabel stage origin")
	}
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || view == nil || h.Origin.Sequence < 1 || h.Origin.Sequence > view.head.Count {
		return fmt.Errorf("relabel stage journal unavailable")
	}
	root := dailyJobRoot(cfg, day)
	index, err := trainingReadContext(ctx, dailyJobIndex(root, h.Origin.Sequence), 128)
	if err != nil || string(index) != h.Origin.Start+"\n" {
		return fmt.Errorf("relabel stage journal start not indexed")
	}
	start, err := readDailyJobObject(ctx, root, h.Origin.Start)
	if err != nil || start.Start == nil || start.Start.Mode != "full_relabel" || start.Attempt != h.Origin.Attempt || start.Start.ConfigSHA256 != s.Config || start.Start.NamedBinarySHA256 != s.Binary {
		return fmt.Errorf("relabel stage journal binding changed")
	}
	checkpoint, checkpointID, err := researchCheckpointHeadContext(ctx, cfg, day, h.Origin.Attempt, h.Origin.Start)
	if err != nil || checkpoint.Count < h.ReadSequence {
		return fmt.Errorf("relabel stage checkpoint unavailable")
	}
	if h.Origin.Sequence < view.head.Count {
		nextID, err := trainingReadContext(ctx, dailyJobIndex(root, h.Origin.Sequence+1), 128)
		if err != nil {
			return err
		}
		next, err := readDailyJobObject(ctx, root, strings.TrimSpace(string(nextID)))
		if err != nil {
			return err
		}
		if next.Kind == "terminal" && (next.Attempt != h.Origin.Attempt || next.End.InputCheckpointSHA256 != checkpointID || next.End.InputsSHA256 != checkpoint.Receipt || next.End.RelabelStageID != h.Stage && !relabelUnacknowledgedIntent(h, s, next.End)) {
			return fmt.Errorf("relabel stage differs from its recorded terminal outcome")
		}
	}
	id := checkpoint.Last
	packed, err := readResearchCheckpointBundleContext(ctx, cfg, checkpoint)
	if err != nil {
		return err
	}
	for n := checkpoint.Count; n >= h.ReadSequence; n-- {
		raw, err := researchCheckpointNodeContext(ctx, cfg, checkpoint, n, packed)
		var node researchCheckpointNode
		if err != nil || trainingHash(raw) != id || trainingJSON(raw, &node) != nil || node.Version != 1 || node.Start != h.Origin.Start || node.Sequence != n {
			return fmt.Errorf("relabel stage checkpoint chain changed")
		}
		if n == h.ReadSequence {
			path, _ := filepath.Rel(cfg.BaseDir(), trainingObject(cfg, h.Stage))
			if id != h.ReadSHA256 || node.Path != filepath.ToSlash(path) || node.Kind != "file" || node.Read.State != "read" || node.Read.SHA256 != h.Stage {
				return fmt.Errorf("relabel stage was not acknowledged as an input")
			}
		}
		id = node.Parent
	}
	return nil
}

func readRelabelStageContext(ctx context.Context, cfg Config) (*fullRelabelStage, *relabelStageHead, error) {
	if err := resolveRelabelIntentContext(ctx, cfg); err != nil {
		return nil, nil, err
	}
	root := relabelStageRoot(cfg)
	marker, me := trainingReadContext(ctx, filepath.Join(root, "activated.json"), 256)
	raw, he := trainingReadContext(ctx, filepath.Join(root, "current.json"), 4096)
	if os.IsNotExist(me) && os.IsNotExist(he) {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
		if len(entries) != 0 {
			return nil, nil, fmt.Errorf("relabel staging missing with existing evidence")
		}
		return nil, nil, nil
	}
	if me != nil || he != nil || string(marker) != `{"version":1}` {
		return nil, nil, fmt.Errorf("activated relabel staging unavailable")
	}
	var head relabelStageHead
	if trainingJSON(raw, &head) != nil || !validRelabelHead(head) || head.Storage != rawStorageID(cfg) {
		return nil, nil, fmt.Errorf("invalid relabel stage pointer")
	}
	if err := verifyRelabelIndexLayout(ctx, root, head, false); err != nil {
		return nil, nil, err
	}
	if err := verifyRelabelIndexCopy(ctx, root, head, raw); err != nil {
		return nil, nil, err
	}
	stage, err := loadRelabelStageContext(ctx, cfg, head.Stage)
	if err != nil {
		return nil, nil, fmt.Errorf("relabel stage content unavailable: %w", err)
	}
	if err := verifyRelabelStageAnchor(ctx, cfg, head, stage); err != nil {
		return nil, nil, err
	}
	if head.Version == 3 && stage.PreviousHead != nil {
		expected, err := json.Marshal(stage.PreviousHead)
		if err != nil {
			return nil, nil, err
		}
		if err := verifyRelabelIndexCopy(ctx, root, *stage.PreviousHead, expected); err != nil {
			return nil, nil, fmt.Errorf("relabel stage predecessor changed: %w", err)
		}
	}
	return stage, &head, nil
}

func saveRelabelStageContext(ctx context.Context, cfg Config, s *fullRelabelStage, prior *relabelStageHead) (*relabelStageHead, error) {
	origin, start, err := relabelCurrentOrigin(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s.Origin = origin
	s.IntentVersion, s.PreviousHead = 1, nil
	if prior != nil {
		previous := *prior
		s.PreviousHead = &previous
	}
	if start.ConfigSHA256 != s.Config || start.NamedBinarySHA256 != s.Binary || !validRelabelStage(cfg, s) {
		return nil, fmt.Errorf("relabel staged configuration changed")
	}
	persisted := *s
	if persisted.Schema == fullRelabelCatalogStage || persisted.Schema == fullRelabelMonthlyStage {
		persisted.Catalog = nil // All checkpoints of this run bind the same immutable catalog.
	}
	raw, err := json.Marshal(persisted)
	if err != nil {
		return nil, err
	}
	id, err := putTrainingBlobContext(ctx, cfg, raw)
	if err != nil {
		return nil, err
	}
	if _, err := trainingBlobContext(ctx, cfg, id); err != nil {
		return nil, err
	} // capture + durable checkpoint before cursor
	capture := researchCapture(ctx)
	capture.mu.Lock()
	w := capture.checkpoint
	head := relabelStageHead{Version: 3, Storage: rawStorageID(cfg), Sequence: 1, Stage: id, Origin: origin, ReadSequence: w.head.Count, ReadSHA256: w.head.Last}
	capture.mu.Unlock()
	if prior != nil {
		head.Sequence = prior.Sequence + 1
		head.LegacyCount = prior.LegacyCount
		if prior.Version < 3 {
			head.LegacyCount = prior.Sequence
		}
	}
	if !validRelabelHead(head) || !validRelabelIntent(head, s) {
		return nil, ErrWorkBudget
	}
	if prior != nil {
		expected, err := json.Marshal(prior)
		if err != nil {
			return nil, err
		}
		actual, err := trainingReadContext(withResearchCapture(ctx, nil), filepath.Join(relabelStageRoot(cfg), "current.json"), 4096)
		if err != nil || !reflect.DeepEqual(actual, expected) {
			return nil, fmt.Errorf("relabel stage pointer changed during checkpoint")
		}
	}
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	root := relabelStageRoot(cfg)
	if err := dailySafeDirectory(root); err != nil {
		return nil, err
	}
	if err := trainingMkdir(root); err != nil {
		return nil, err
	}
	index := relabelIndexPath(root, head)
	if err := dailySafeDirectory(filepath.Dir(index)); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(index); !os.IsNotExist(err) {
		return nil, fmt.Errorf("relabel stage version already exists or unavailable")
	}
	encoded, err := json.Marshal(head)
	if err != nil {
		return nil, err
	}
	// The immutable stage already binds the previous pointer and is acknowledged
	// by the input checkpoint. Persist its intent before the multi-file indexes.
	if err := durablefile.Write(filepath.Join(root, "pending.json"), encoded, 0600); err != nil {
		return nil, err
	}
	if err := trainingMkdir(filepath.Dir(index)); err != nil {
		return nil, err
	}
	if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
		return nil, err
	}
	if err := durablefile.Write(index, encoded, 0600); err != nil {
		return nil, err
	}
	if err := durablefile.Write(filepath.Join(root, "current.json"), encoded, 0600); err != nil {
		return nil, err
	}
	return &head, nil
}
