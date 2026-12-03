package aistrat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"tradertip/internal/rawdata"

	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

// One atomic head binds immutable label files and recommendation-model bytes.
// Staging writes no active files. Failed and abandoned objects remain unreferenced;
// old snapshots and legacy inputs are retained, never garbage-collected here.
const trainingMaxBytes = 64 << 20

var errNoTrainingModel = errors.New("no saved training model")
var errTrainingFileReplaced = errors.New("training file replaced during read")

type trainingManifest struct {
	Version int               `json:"version"`
	Parent  string            `json:"parent,omitempty"`
	Files   map[string]string `json:"files"`
	Model   string            `json:"model,omitempty"`
}

type trainingHead struct {
	Version  int    `json:"version"`
	Manifest string `json:"manifest"`
}

type trainingSnapshot struct {
	cfg    Config
	id     string
	legacy bool
	trainingManifest
}

func trainingRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "training-store") }
func trainingHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func trainingDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func trainingObject(cfg Config, digest string) string {
	return filepath.Join(trainingRoot(cfg), "objects", digest[:2], digest)
}

func trainingMkdir(path string) error {
	st, err := os.Lstat(path)
	if err == nil {
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("training directory is not regular: %s", path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return err
	}
	if err := trainingMkdir(parent); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	d, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func trainingRead(path string, maximum int64) ([]byte, error) {
	return trainingReadContext(context.Background(), path, maximum)
}

func trainingReadContext(ctx context.Context, path string, maximum int64) (raw []byte, err error) {
	defer func() {
		if captureErr := observeResearchRead(ctx, path, "file", raw, err); captureErr != nil {
			raw = nil
			err = errors.Join(err, captureErr)
		}
	}()
	// Missing and refused targets consume the same configured file allowance.
	if err := workSpend(ctx, path, 0, 0); err != nil {
		return nil, err
	}
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	// Reject links in all components, not just the final filename.
	for p := path; ; p = filepath.Dir(p) {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("training path contains a symlink")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maximum {
		return nil, fmt.Errorf("training file outside byte budget or nonregular")
	}
	if err := workSpend(ctx, path, st.Size(), 0); err != nil {
		return nil, err
	}
	raw, err = io.ReadAll(workReader{ctx, io.LimitReader(f, maximum+1)})
	if err != nil {
		return nil, err
	}
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	finished, statErr := f.Stat()
	named, pathErr := os.Lstat(path)
	if int64(len(raw)) > maximum || int64(len(raw)) != st.Size() || statErr != nil || pathErr != nil || !named.Mode().IsRegular() || finished.Size() != st.Size() || !finished.ModTime().Equal(st.ModTime()) {
		return nil, fmt.Errorf("training read failed or exceeded byte budget")
	}
	if !os.SameFile(st, named) {
		return nil, errTrainingFileReplaced
	}
	return raw, nil
}

func trainingJSON(raw []byte, target any) error {
	if strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid training JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing training JSON")
	}
	return nil
}

func trainingTicker(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func trainingKey(key string) bool {
	p := strings.Split(key, "/")
	if len(p) == 1 {
		return key == "dataset.tsv" || strings.HasSuffix(key, ".txt") && trainingTicker(strings.TrimSuffix(key, ".txt"))
	}
	if len(p) != 4 {
		return false
	}
	day := strings.Join(p[:3], "-")
	t, err := time.Parse("2006-01-02", day)
	if err != nil || t.Format("2006-01-02") != day {
		return false
	}
	return p[3] == ".covered" || strings.HasSuffix(p[3], ".txt") && trainingTicker(strings.TrimSuffix(p[3], ".txt"))
}

func trainingBlob(cfg Config, digest string) ([]byte, error) {
	return trainingBlobContext(context.Background(), cfg, digest)
}

func trainingBlobContext(ctx context.Context, cfg Config, digest string) ([]byte, error) {
	if !trainingDigest(digest) {
		return nil, fmt.Errorf("invalid training digest")
	}
	raw, err := trainingReadContext(ctx, trainingObject(cfg, digest), trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if trainingHash(raw) != digest {
		return nil, fmt.Errorf("training object checksum mismatch")
	}
	return raw, nil
}

func putTrainingBlob(cfg Config, raw []byte) (string, error) {
	return putTrainingBlobContext(context.Background(), cfg, raw)
}

func putTrainingBlobContext(ctx context.Context, cfg Config, raw []byte) (string, error) {
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if len(raw) > trainingMaxBytes {
		return "", fmt.Errorf("training object exceeds byte budget")
	}
	digest := trainingHash(raw)
	path := trainingObject(cfg, digest)
	if _, err := os.Lstat(path); err == nil {
		_, err = trainingBlobContext(ctx, cfg, digest)
		return digest, err
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := trainingMkdir(filepath.Dir(path)); err != nil {
		return "", err
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		return "", err
	}
	return digest, nil
}

func readTrainingSnapshot(cfg Config) (*trainingSnapshot, error) {
	return readTrainingSnapshotContext(context.Background(), cfg)
}

func readTrainingSnapshotContext(ctx context.Context, cfg Config) (*trainingSnapshot, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	activated, err := trainingStoreActivatedContext(ctx, cfg)
	if err != nil {
		return nil, err
	}
	head, err := trainingReadContext(ctx, filepath.Join(trainingRoot(cfg), "current.json"), 4096)
	if os.IsNotExist(err) {
		if activated {
			return nil, fmt.Errorf("activated training store lost its head; legacy fallback forbidden")
		}
		return readLegacyTrainingContext(ctx, cfg)
	}
	if err != nil {
		return nil, err
	}
	var h trainingHead
	if trainingJSON(head, &h) != nil || h.Version != 1 || !trainingDigest(h.Manifest) {
		return nil, fmt.Errorf("invalid training head; legacy fallback forbidden")
	}
	raw, err := trainingBlobContext(ctx, cfg, h.Manifest)
	if err != nil {
		return nil, err
	}
	var m trainingManifest
	if trainingJSON(raw, &m) != nil || m.Version != 1 || m.Files == nil || len(m.Files) > 500000 {
		return nil, fmt.Errorf("invalid training manifest")
	}
	if m.Parent != "" && !trainingDigest(strings.TrimPrefix(m.Parent, "legacy:")) {
		return nil, fmt.Errorf("invalid training parent")
	}
	if m.Model != "" && !trainingDigest(m.Model) {
		return nil, fmt.Errorf("invalid training model reference")
	}
	for key, digest := range m.Files {
		if !trainingKey(key) || !trainingDigest(digest) {
			return nil, fmt.Errorf("invalid training file reference")
		}
	}
	return &trainingSnapshot{cfg: cfg, id: h.Manifest, trainingManifest: m}, nil
}

func trainingStoreActivated(cfg Config) (bool, error) {
	return trainingStoreActivatedContext(context.Background(), cfg)
}

func trainingStoreActivatedContext(ctx context.Context, cfg Config) (bool, error) {
	raw, err := trainingReadContext(ctx, filepath.Join(trainingRoot(cfg), "activated.json"), 4096)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(raw, []byte(`{"version":1}`)) {
		return false, fmt.Errorf("invalid training activation record")
	}
	return true, nil
}
func ensureTrainingActivation(cfg Config) error {
	active, err := trainingStoreActivated(cfg)
	if err != nil {
		return err
	}
	if active {
		return nil
	}
	return durablefile.Write(filepath.Join(trainingRoot(cfg), "activated.json"), []byte(`{"version":1}`), 0600)
}

func readLegacyTraining(cfg Config) (*trainingSnapshot, error) {
	return readLegacyTrainingContext(context.Background(), cfg)
}

func readLegacyTrainingContext(ctx context.Context, cfg Config) (*trainingSnapshot, error) {
	m := trainingManifest{Version: 1, Files: map[string]string{}}
	root := filepath.Join(cfg.BaseDir(), "labeled")
	if st, err := os.Lstat(root); err == nil && !st.IsDir() {
		return nil, fmt.Errorf("legacy labels directory is nonregular")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	err := researchWalkDirContext(ctx, root, func(path string, de fs.DirEntry, err error) error {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if os.IsNotExist(err) && path == root {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if de.IsDir() {
			if rel == "." {
				return nil
			}
			parts := strings.Split(rel, "/")
			if len(parts) > 3 {
				return filepath.SkipDir
			}
			for _, p := range parts {
				for _, c := range p {
					if c < '0' || c > '9' {
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		if !trainingKey(rel) {
			return nil
		}
		raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
		if err != nil {
			return err
		}
		m.Files[rel] = trainingHash(raw)
		return nil
	})
	if err != nil {
		return nil, err
	}
	raw, err := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "model.json"), trainingMaxBytes)
	if err == nil {
		m.Model = trainingHash(raw)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return &trainingSnapshot{cfg: cfg, id: "legacy:" + trainingHash(encoded), legacy: true, trainingManifest: m}, nil
}

func (v *trainingSnapshot) file(key string) ([]byte, error) {
	return v.fileContext(context.Background(), key)
}

func (v *trainingSnapshot) fileContext(ctx context.Context, key string) ([]byte, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	digest, ok := v.Files[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	if !v.legacy {
		return trainingBlobContext(ctx, v.cfg, digest)
	}
	raw, err := trainingReadContext(ctx, filepath.Join(v.cfg.BaseDir(), "labeled", filepath.FromSlash(key)), trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if trainingHash(raw) != digest {
		return nil, fmt.Errorf("legacy training input changed during read")
	}
	return raw, nil
}

func (v *trainingSnapshot) model() ([]byte, error) { return v.modelContext(context.Background()) }

func (v *trainingSnapshot) modelContext(ctx context.Context) ([]byte, error) {
	raw, err := v.readModelContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := verifyClassifierModelInputs(ctx, v.cfg, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (v *trainingSnapshot) readModelContext(ctx context.Context) ([]byte, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if v.Model == "" {
		return nil, os.ErrNotExist
	}
	if !v.legacy {
		return trainingBlobContext(ctx, v.cfg, v.Model)
	}
	raw, err := trainingReadContext(ctx, filepath.Join(v.cfg.BaseDir(), "models", "model.json"), trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if trainingHash(raw) != v.Model {
		return nil, fmt.Errorf("legacy model changed during read")
	}
	return raw, nil
}

func (v *trainingSnapshot) importLegacy() error { return v.importLegacyContext(context.Background()) }

func (v *trainingSnapshot) importLegacyContext(ctx context.Context) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	if !v.legacy {
		return nil
	}
	for key := range v.Files {
		raw, err := v.fileContext(ctx, key)
		if err != nil {
			return err
		}
		if _, err := putTrainingBlobContext(ctx, v.cfg, raw); err != nil {
			return err
		}
	}
	if v.Model != "" {
		raw, err := v.modelContext(ctx)
		if err != nil {
			return err
		}
		if _, err := putTrainingBlobContext(ctx, v.cfg, raw); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(v.trainingManifest)
	if err != nil {
		return err
	}
	_, err = putTrainingBlobContext(ctx, v.cfg, raw)
	return err
}

// Caller holds the process lock. Only this final write changes the active view.
func commitTraining(v *trainingSnapshot, files map[string]string, model string) (*trainingSnapshot, error) {
	return commitTrainingContext(context.Background(), v, files, model)
}

func commitTrainingContext(ctx context.Context, v *trainingSnapshot, files map[string]string, model string) (*trainingSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !v.legacy && model == v.Model && len(files) == len(v.Files) {
		same := true
		for key, digest := range files {
			if v.Files[key] != digest {
				same = false
				break
			}
		}
		if same {
			if err := ensureTrainingActivation(v.cfg); err != nil {
				return nil, err
			}
			return v, nil
		}
	}
	m := trainingManifest{Version: 1, Parent: v.id, Files: files, Model: model}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	id, err := putTrainingBlobContext(ctx, v.cfg, raw)
	if err != nil {
		return nil, err
	}
	head, err := json.Marshal(trainingHead{Version: 1, Manifest: id})
	if err != nil {
		return nil, err
	}
	// Cancellation before the atomic head write must leave the old snapshot
	// active. Once committed, always finish publication rather than report that
	// nothing changed. Unreferenced staging objects are safe to retain.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := durablefile.Write(filepath.Join(trainingRoot(v.cfg), "current.json"), head, 0600); err != nil {
		return nil, err
	}
	if err := ensureTrainingActivation(v.cfg); err != nil {
		return nil, err
	}
	return &trainingSnapshot{cfg: v.cfg, id: id, trainingManifest: m}, nil
}

func withTrainingUpdate(cfg Config, fn func(*trainingSnapshot) (*trainingSnapshot, error)) (*trainingSnapshot, error) {
	return withTrainingUpdateContext(context.Background(), cfg, fn)
}

func withTrainingUpdateContext(ctx context.Context, cfg Config, fn func(*trainingSnapshot) (*trainingSnapshot, error)) (*trainingSnapshot, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	unlock, err := lockTrainingStore(trainingRoot(cfg))
	if err != nil {
		return nil, err
	}
	defer unlock()
	v, err := readTrainingSnapshotContext(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := v.importLegacyContext(ctx); err != nil {
		return nil, err
	}
	return fn(v)
}

func trainingKeys(v *trainingSnapshot) []string {
	keys := make([]string, 0, len(v.Files))
	for key := range v.Files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func copyTrainingFiles(v *trainingSnapshot) map[string]string {
	files := make(map[string]string, len(v.Files))
	for key, digest := range v.Files {
		files[key] = digest
	}
	return files
}

func trainingLabelKey(row LabeledBar) (string, error) {
	if row.Observation.Schema == RawOHLCVSchema {
		return "", fmt.Errorf("raw OHLCV needs causal feature reconstruction before labeling")
	}
	if !trainingTicker(row.Ticker) || row.Bar.Time.IsZero() || !trainingOHLC(row.Bar) {
		return "", fmt.Errorf("invalid labeled ticker/time")
	}
	return row.Bar.Time.In(mskZone).Format("2006/01/02/") + row.Ticker + ".txt", nil
}

func trainingOHLC(b Bar) bool {
	for _, v := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return b.Open > 0 && b.Close > 0 && b.Low > 0 && b.Low <= math.Min(b.Open, b.Close) && b.High >= math.Max(b.Open, b.Close) && b.Volume >= 0
}

func trainingRaw(ticker, line string, day time.Time) (BarRecord, error) {
	// A caller may pass the writer's single complete record, including its
	// transport delimiter. Do not trim whitespace inside observation metadata.
	if strings.HasSuffix(line, "\n") {
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
	}
	parts := strings.Split(line, "\t")
	interval, clockErr := rawdata.SourceInterval(parts)
	if clockErr != nil {
		return BarRecord{}, fmt.Errorf("raw volume units unverified: %w", clockErr)
	}
	if _, err := rawdata.ShareVolume(parts[5]); err != nil {
		return BarRecord{}, err
	}
	if len(parts) < 7 {
		return BarRecord{}, fmt.Errorf("raw row lacks OHLCV fields")
	}
	for _, p := range parts[1:6] {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return BarRecord{}, fmt.Errorf("invalid raw OHLCV number")
		}
	}
	rec, ok := decodeLine(ticker, line)
	if !ok || rec.Bar.Time.Second() != 0 || rec.Bar.Time.Nanosecond() != 0 || !rec.Bar.Time.Equal(rawdata.Bucket(rec.Bar.Time, interval)) || !trainingOHLC(rec.Bar) || rec.Bar.Time.In(mskZone).Format("2006-01-02") != day.In(mskZone).Format("2006-01-02") {
		return BarRecord{}, fmt.Errorf("invalid raw OHLC/time/date")
	}
	return rec, nil
}

func appendTrainingRows(cfg Config, files map[string]string, rows []LabeledBar, read func(string) ([]byte, error)) error {
	return appendTrainingRowsContext(context.Background(), cfg, files, rows, read)
}

func appendTrainingRowsContext(ctx context.Context, cfg Config, files map[string]string, rows []LabeledBar, read func(string) ([]byte, error)) error {
	grouped := map[string][]LabeledBar{}
	for _, row := range rows {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		key, err := trainingLabelKey(row)
		if err != nil {
			return err
		}
		grouped[key] = append(grouped[key], row)
	}
	for key, additions := range grouped {
		if err := workCheck(ctx); err != nil {
			return err
		}
		var previous []byte
		if _, ok := files[key]; ok {
			var err error
			previous, err = read(key)
			if err != nil {
				return err
			}
		}
		seen := map[string]string{}
		for _, line := range strings.Split(string(previous), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			row, ok := decodeDatasetLine(strings.TrimSuffix(filepath.Base(key), ".txt"), line)
			if !ok {
				return fmt.Errorf("invalid existing training record: %s", key)
			}
			seen[row.Bar.Time.UTC().Format(time.RFC3339Nano)] = canonicalTrainingRow(row)
		}
		var out bytes.Buffer
		out.Write(previous)
		if len(previous) > 0 && previous[len(previous)-1] != '\n' {
			out.WriteByte('\n')
		}
		for _, row := range additions {
			line := canonicalTrainingRow(row)
			if _, ok := decodeDatasetLine(row.Ticker, line); !ok {
				return fmt.Errorf("invalid new training record")
			}
			key := row.Bar.Time.UTC().Format(time.RFC3339Nano)
			if previous, exists := seen[key]; exists {
				if previous != line {
					return fmt.Errorf("conflicting duplicate training record")
				}
				continue
			}
			seen[key] = line
			out.WriteString(line)
		}
		digest, err := putTrainingBlobContext(ctx, cfg, out.Bytes())
		if err != nil {
			return err
		}
		files[key] = digest
	}
	return nil
}

func canonicalTrainingRow(row LabeledBar) string {
	row.Bar.Time = row.Bar.Time.In(mskZone)
	row.LabelKnownAt = row.LabelKnownAt.UTC()
	row.Observation.PreviousTime = row.Observation.PreviousTime.UTC()
	return encodeDatasetLine(row)
}

type trainingBatch struct {
	base                *trainingSnapshot
	files               map[string]string
	requireCleanStorage bool                        // automatic catch-up cannot perform explicit recovery
	completedEOD        bool                        // increment local counter in the same publication critical section
	beforePublish       func(context.Context) error // optional state fence, caller owns strategy mu
}

func beginTrainingBatch(cfg Config) (*trainingBatch, error) {
	return beginTrainingBatchContext(context.Background(), cfg)
}

func beginTrainingBatchContext(ctx context.Context, cfg Config) (*trainingBatch, error) {
	v, err := withTrainingUpdateContext(ctx, cfg, func(v *trainingSnapshot) (*trainingSnapshot, error) { return v, nil })
	if err != nil {
		return nil, err
	}
	return &trainingBatch{base: v, files: map[string]string{}}, nil
}

func (b *trainingBatch) append(rows []LabeledBar) error {
	return b.appendContext(context.Background(), rows)
}

func (b *trainingBatch) appendContext(ctx context.Context, rows []LabeledBar) error {
	return appendTrainingRowsContext(ctx, b.base.cfg, b.files, rows, func(key string) ([]byte, error) { return trainingBlobContext(ctx, b.base.cfg, b.files[key]) })
}

func (b *trainingBatch) commit(model []byte) (*trainingSnapshot, error) {
	return b.commitContext(context.Background(), model)
}

func (b *trainingBatch) commitContext(ctx context.Context, model []byte) (*trainingSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return withTrainingUpdateContext(ctx, b.base.cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
		if current.id != b.base.id {
			return nil, fmt.Errorf("training data/model changed during rebuild; staged candidate rejected")
		}
		modelID := current.Model
		if model != nil {
			var err error
			modelID, err = putClassifierModelContext(ctx, current.cfg, model)
			if err != nil {
				return nil, err
			}
		}
		return commitTrainingContext(ctx, current, b.files, modelID)
	})
}

// ExportTrainingSnapshot uses the legacy directory layout and includes required
// model dependencies in a new destination. It never changes the active head.
func ExportTrainingSnapshot(cfg Config, destination string) error {
	return ExportTrainingSnapshotAt(cfg, destination, "")
}

func ExportTrainingSnapshotAt(cfg Config, destination, version string) error {
	v, err := readTrainingSnapshot(cfg)
	if err != nil {
		return err
	}
	if version != "" && version != v.id {
		id := strings.TrimPrefix(version, "legacy:")
		raw, err := trainingBlob(cfg, id)
		if err != nil {
			return err
		}
		var m trainingManifest
		if trainingJSON(raw, &m) != nil || m.Version != 1 || m.Files == nil {
			return fmt.Errorf("invalid historical training version")
		}
		for key, digest := range m.Files {
			if !trainingKey(key) || !trainingDigest(digest) {
				return fmt.Errorf("invalid historical file reference")
			}
		}
		if m.Model != "" && !trainingDigest(m.Model) {
			return fmt.Errorf("invalid historical model reference")
		}
		v = &trainingSnapshot{cfg: cfg, id: version, trainingManifest: m}
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		return fmt.Errorf("export destination must not exist")
	}
	if err := trainingMkdir(destination); err != nil {
		return err
	}
	for _, key := range trainingKeys(v) {
		raw, err := v.file(key)
		if err != nil {
			return err
		}
		if err := durablefile.Write(filepath.Join(destination, "labeled", filepath.FromSlash(key)), raw, 0600); err != nil {
			return err
		}
	}
	if v.Model != "" {
		ctx := context.Background()
		raw, err := v.readModelContext(ctx)
		if err != nil {
			return err
		}
		ref, err := classifierModelInputReference(raw)
		if err != nil {
			return err
		}
		if ref.RawInputsFileCount != 0 {
			receipt, _, err := ref.read(ctx, v.cfg)
			if err != nil {
				return err
			}
			dest := Config{Storage: StorageCfg{Path: destination}}
			if _, err := putTrainingBlobContext(ctx, dest, receipt); err != nil {
				return err
			}
		}
		if err := durablefile.Write(filepath.Join(destination, "models", "model.json"), raw, 0600); err != nil {
			return err
		}
	}
	identity, err := json.Marshal(map[string]string{"version": v.id})
	if err != nil {
		return err
	}
	return durablefile.Write(filepath.Join(destination, "snapshot.json"), identity, 0600)
}

func TrainingSnapshotInfo(cfg Config) (map[string]any, error) {
	v, err := readTrainingSnapshot(cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{"version": v.id, "parent": v.Parent, "files": len(v.Files), "model": v.Model, "legacy": v.legacy}, nil
}

// ModelArtifactPath resolves and verifies the authoritative model version.
// models/model.json is read only when no versioned head exists.
func (s *AIStrategy) ModelArtifactPath() (string, error) {
	v, err := readTrainingSnapshot(s.cfg)
	if err != nil {
		return "", err
	}
	if v.Model == "" {
		if !v.legacy {
			return "", os.ErrNotExist
		}
		return filepath.Join(s.cfg.BaseDir(), "models", "model.json"), nil
	}
	if _, err := v.model(); err != nil {
		return "", err
	}
	if v.legacy {
		return filepath.Join(s.cfg.BaseDir(), "models", "model.json"), nil
	}
	return trainingObject(s.cfg, v.Model), nil
}

func trainingModelIdentity(cfg Config) (string, error) {
	return trainingModelIdentityContext(context.Background(), cfg)
}

func trainingModelIdentityContext(ctx context.Context, cfg Config) (string, error) {
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if _, err := os.Lstat(filepath.Join(trainingRoot(cfg), "current.json")); os.IsNotExist(err) {
		activated, err := trainingStoreActivatedContext(ctx, cfg)
		if err != nil {
			return "", err
		}
		if activated {
			return "", fmt.Errorf("activated training store lost its head; legacy fallback forbidden")
		}
		raw, err := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "model.json"), trainingMaxBytes)
		if os.IsNotExist(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return trainingHash(raw), nil
	}
	v, err := readTrainingSnapshotContext(ctx, cfg)
	if err != nil {
		return "", err
	}
	return v.Model, nil
}

func (s *AIStrategy) persistTrainingModel(candidate *TradingModel) error {
	if s.storageError != "" {
		return fmt.Errorf("training storage integrity failure is latched; explicit recovery required: %s", s.storageError)
	}
	raw, err := candidate.modelBytes()
	if err != nil {
		return err
	}
	s.log("[aistrat] кандидат обучен; публикация модели")
	v, err := withTrainingUpdate(s.cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
		if current.Model != s.modelStorageID {
			return nil, fmt.Errorf("stored model changed in another process; reload required")
		}
		id, err := putClassifierModelContext(context.Background(), s.cfg, raw)
		if err != nil {
			return nil, err
		}
		return commitTraining(current, current.Files, id)
	})
	if err != nil {
		return err
	}
	s.modelStorageID = v.Model
	return nil
}

// Caller holds s.mu. Labels and weights come from one pinned immutable view.
func (s *AIStrategy) loadStoredTraining() error {
	v, err := readTrainingSnapshot(s.cfg)
	if err != nil {
		return err
	}
	if v.Model == "" {
		return errNoTrainingModel
	}
	raw, err := v.model()
	if err != nil {
		return err
	}
	candidate := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	if err := candidate.loadModelBytes(raw); err != nil {
		return err
	}
	ds, err := loadTrainingDataset(v, time.Time{})
	if err != nil {
		return err
	}
	if len(ds) > 0 {
		ds = s.trimWindow(ds, latestLabelObservation(ds))
	}
	s.mdl, s.dataset, s.modelStorageID = candidate, ds, v.Model
	s.invalidateRecommendationsLocked()
	s.storageError = ""
	return nil
}

func (s *AIStrategy) ResetTrainingData() error {
	_, err := s.ResetTrainingDataContext(context.Background())
	return err
}

func (s *AIStrategy) InvalidateTrainingCoverage(from, to time.Time) error {
	_, err := s.InvalidateTrainingCoverageContext(context.Background(), from, to)
	return err
}

func trainingDayCovered(v *trainingSnapshot, day time.Time) bool {
	prefix := day.In(mskZone).Format("2006/01/02/")
	for key := range v.Files {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func markTrainingDayCovered(cfg Config, day time.Time) error {
	_, err := withTrainingUpdate(cfg, func(v *trainingSnapshot) (*trainingSnapshot, error) {
		id, err := putTrainingBlob(cfg, []byte{})
		if err != nil {
			return nil, err
		}
		files := copyTrainingFiles(v)
		files[day.In(mskZone).Format("2006/01/02/")+".covered"] = id
		return commitTraining(v, files, v.Model)
	})
	return err
}

func readRawTrainingDay(cfg Config, day time.Time) ([]BarRecord, error) {
	root := filepath.Join(cfg.BaseDir(), "raw", day.In(mskZone).Format("2006/01/02"))
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []BarRecord
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
			continue
		}
		ticker := strings.TrimSuffix(entry.Name(), ".txt")
		if !trainingTicker(ticker) {
			return nil, fmt.Errorf("invalid raw ticker")
		}
		raw, err := trainingRead(filepath.Join(root, entry.Name()), trainingMaxBytes)
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			rec, err := trainingRaw(ticker, line, day)
			if err != nil {
				return nil, fmt.Errorf("raw %s:%d: %w", ticker, i+1, err)
			}
			out = append(out, rec)
		}
	}
	return out, nil
}
