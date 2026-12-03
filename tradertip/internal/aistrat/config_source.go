package aistrat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

const ConfigFileSchema = "ai-config-v1"
const ConfigMaxBytes = 1 << 20

type ConfigEvidence struct {
	Schema               string  `json:"schema"`
	Status               string  `json:"status"`
	Reason               string  `json:"reason,omitempty"`
	ReadOnly             bool    `json:"readOnly"`
	Available            bool    `json:"available"`
	FilePresent          *bool   `json:"filePresent"`
	SourceSHA256         *string `json:"sourceSHA256"`
	SourceBytes          *int    `json:"sourceBytes"`
	LegacyUnversioned    bool    `json:"legacyUnversioned"`
	StorageSelector      string  `json:"storageSelector"`
	RelativeStorageRoot  bool    `json:"relativeStorageRoot"`
	LegacyDataDirIgnored bool    `json:"legacyDataDirIgnored"`
	TrainingEligible     bool    `json:"trainingEligible"`
	ExecutionAuthorized  bool    `json:"executionAuthorized"`
	ValidatedOOS         bool    `json:"validatedOOS"`
	LiveApproved         bool    `json:"liveApproved"`
}

func (e ConfigEvidence) Clone() ConfigEvidence {
	if e.FilePresent != nil {
		v := *e.FilePresent
		e.FilePresent = &v
	}
	if e.SourceSHA256 != nil {
		v := *e.SourceSHA256
		e.SourceSHA256 = &v
	}
	if e.SourceBytes != nil {
		v := *e.SourceBytes
		e.SourceBytes = &v
	}
	return e
}
func configEvidence() ConfigEvidence {
	return ConfigEvidence{Schema: "ai-config-source-v1", ReadOnly: true, StorageSelector: "storage.path"}
}
func configFailure(reason string, present *bool) (Config, ConfigEvidence, error) {
	e := configEvidence()
	e.Status = "REVIEW_REQUIRED"
	e.Reason = reason
	e.FilePresent = present
	return Config{}, e, fmt.Errorf("AI configuration: %s", reason)
}

// Validate names before any filesystem observation, then inspect parents from
// root to child so a parent symlink is rejected before touching its target.
func configLexicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("CONFIG_PATH")
	}
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") {
			return "", fmt.Errorf("CONFIG_PATH_RESTRICTED")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	for _, name := range []string{"Library/Keychains", "Library/Cookies", "Library/Safari", "Library/Messages", "Library/Mail", "Library/Preferences/jetbrains", "Library/Caches/JetBrains", "Library/Logs/JetBrains", "Library/Application Support/Google/Chrome", "Library/Application Support/Firefox", "Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge", "Library/Application Support/Code", "Library/Application Support/JetBrains"} {
		if strings.Contains(filepath.ToSlash(abs), "/"+name) {
			return "", fmt.Errorf("CONFIG_PATH_RESTRICTED")
		}
	}
	return abs, nil
}

func configSafePath(path string, missingOK bool) (string, os.FileInfo, error) {
	abs, err := configLexicalPath(path)
	if err != nil {
		return "", nil, err
	}
	var parts []string
	for p := abs; ; p = filepath.Dir(p) {
		parts = append(parts, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		info, err := os.Lstat(p)
		if err != nil {
			if missingOK && os.IsNotExist(err) {
				return abs, nil, nil
			}
			return "", nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("CONFIG_PATH_SYMLINK")
		}
		if p == abs {
			return abs, info, nil
		}
		if !info.IsDir() {
			return "", nil, fmt.Errorf("CONFIG_PARENT_TYPE")
		}
	}
	return "", nil, fmt.Errorf("CONFIG_PATH")
}

func configBytes(path string) (raw []byte, missing bool, err error) {
	abs, before, err := configSafePath(path, false)
	if err != nil {
		return nil, os.IsNotExist(err), err
	}
	if !before.Mode().IsRegular() || before.Size() > ConfigMaxBytes {
		return nil, false, fmt.Errorf("CONFIG_SIZE_OR_TYPE")
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, false, err
	}
	defer func() {
		if e := f.Close(); err == nil && e != nil {
			err = e
		}
	}()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, false, fmt.Errorf("CONFIG_CHANGED")
	}
	raw, err = io.ReadAll(io.LimitReader(f, ConfigMaxBytes+1))
	if err != nil || len(raw) > ConfigMaxBytes {
		return nil, false, fmt.Errorf("CONFIG_READ")
	}
	after, e := f.Stat()
	_, named, e2 := configSafePath(abs, false)
	if e != nil || e2 != nil || !os.SameFile(before, after) || !os.SameFile(before, named) || before.Size() != int64(len(raw)) || before.Size() != after.Size() || before.Size() != named.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(named.ModTime()) {
		return nil, false, fmt.Errorf("CONFIG_CHANGED")
	}
	return raw, false, nil
}

func finiteConfigValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !finiteConfigValue(v.Field(i)) {
				return false
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if !finiteConfigValue(v.Index(i)) {
				return false
			}
		}
	case reflect.Float64:
		return coreFinite(v.Float())
	}
	return true
}
func ValidateFileConfig(c Config) error {
	bad := func() error { return fmt.Errorf("AI configuration: INVALID_PARAMETERS") }
	if _, err := c.Finalization.Normalized(c.AnalysisIntervalMin); err != nil {
		return bad()
	}
	if _, err := c.CatchUpWork.normalized(); err != nil {
		return bad()
	}
	if !finiteConfigValue(reflect.ValueOf(c)) || c.AnalysisIntervalMin <= 0 || c.AnalysisIntervalMin > 1440 || 1440%c.AnalysisIntervalMin != 0 || c.Timeframe == "" || len(c.Timeframe) > 64 || c.Storage.Format != "file" || strings.TrimSpace(c.Storage.Path) == "" {
		return bad()
	}
	// This is lexical validation only: do not inspect or create a storage root.
	if _, err := configLexicalPath(c.Storage.Path); err != nil {
		return bad()
	}
	if strings.ContainsAny(c.Storage.Path, "\x00\r\n") || len(c.Storage.Path) > 4096 {
		return bad()
	}
	if c.Model.Algorithm != "gbm" || c.Model.ClassWeights != "auto" || c.Model.ForecastRetrainDays > 1000000 || validateModelCore(savedModel{Cfg: c.Model, NFeatures: FeatureDim(c)}) != nil {
		return bad()
	}
	known := map[string]bool{}
	for _, name := range strategy.NewSet(strategy.SetConfig{}).Names() {
		known[name] = true
	}
	seen := map[string]bool{}
	if len(c.StrategyNames) > 128 {
		return bad()
	}
	for _, name := range c.StrategyNames {
		if !known[name] || seen[name] {
			return bad()
		}
		seen[name] = true
	}
	if c.Labeling.Mode != "clean" && c.Labeling.Mode != "pivot" || c.Labeling.LookaheadBars <= 0 || c.Labeling.LookbackBars <= 0 || c.Labeling.PivotWindow <= 0 || c.Labeling.MaxPointsPerDay < 0 {
		return bad()
	}
	for _, n := range []int{c.Labeling.LookaheadBars, c.Labeling.LookbackBars, c.Labeling.PivotWindow, c.Labeling.MaxPointsPerDay, c.Model.RetrainWindowDays, c.Model.ValDays, c.Model.CatchUpWindowDays, c.Shape.Days, c.Shape.MinDays, c.Shape.WeekMinDays, c.Shape.Smooth, c.Shape.AnalogK, c.Shape.PathMaxRows, c.Reversal.LookbackBars, c.Reversal.LowWindowBars, c.Reversal.MinMinima, c.MinGate.WindowBars} {
		if n < 0 || n > 1000000 {
			return bad()
		}
	}
	for _, v := range []float64{c.Labeling.NoBuyRoundTripPct, c.Labeling.MinProfitPct, c.Labeling.MaxDrawdownPct, c.Labeling.MinPairProfitPct, c.Shape.RecencyHalflife, c.Shape.OutlierMult, c.Shape.PathLambda, c.Reversal.DeclinePct, c.Reversal.BouncePct, c.Reversal.ChasePct, c.Reversal.MinReturnPct, c.Reversal.StopBufferPct, c.MinGate.MaxAboveMinPct} {
		if v < 0 {
			return bad()
		}
	}
	if c.Shape.AnalogWeight < 0 || c.Shape.AnalogWeight > 1 || c.Shape.PathValFrac < 0 || c.Shape.PathValFrac >= 1 || c.MinGate.MaxRangePos < 0 || c.MinGate.MaxRangePos > 1 || len(c.Shape.AmpByH) > 4 || len(c.Shape.PathHorizons) > 1024 {
		return bad()
	}
	if c.Shape.AnalogMode != "" && c.Shape.AnalogMode != "mean" && c.Shape.AnalogMode != "median" {
		return bad()
	}
	seenH := map[int]bool{}
	for _, n := range c.Shape.PathHorizons {
		if n <= 0 || n > 1440/c.AnalysisIntervalMin || seenH[n] {
			return bad()
		}
		seenH[n] = true
	}
	return nil
}

// Empty optional path preserves builtins. A missing explicit file is an error,
// never a request to publish defaults or select a different model-store root.
func ReadConfigSource(path string) (Config, ConfigEvidence, error) {
	if path == "" {
		cfg := DefaultConfig()
		e := configEvidence()
		e.Status = "BUILTIN_DEFAULTS"
		e.Reason = "NO_FILE_SELECTED"
		e.Available = true
		e.RelativeStorageRoot = !filepath.IsAbs(cfg.BaseDir())
		return cfg, e, nil
	}
	raw, missing, err := configBytes(path)
	if missing {
		no := false
		cfg, e, err := configFailure("EXPLICIT_CONFIG_MISSING", &no)
		e.Status = "MISSING"
		return cfg, e, err
	}
	if err != nil {
		return configFailure("SOURCE_UNAVAILABLE_OR_UNSAFE", nil)
	}
	return DecodeConfigSource(raw)
}
func DecodeConfigSource(raw []byte) (Config, ConfigEvidence, error) {
	present := true
	fail := func(reason string) (Config, ConfigEvidence, error) { return configFailure(reason, &present) }
	if len(raw) == 0 || len(raw) > ConfigMaxBytes || strictjson.Check(raw) != nil {
		return fail("INVALID_DOCUMENT")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return fail("OBJECT_REQUIRED")
	}
	legacy := true
	if value, has := fields["schema"]; has {
		var schema string
		if json.Unmarshal(value, &schema) != nil || schema != ConfigFileSchema {
			return fail("UNSUPPORTED_SCHEMA")
		}
		delete(fields, "schema")
		legacy = false
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return fail("INVALID_DOCUMENT")
	}
	cfg := DefaultConfig()
	if strictjson.Overlay(encoded, &cfg) != nil {
		return fail("INVALID_FIELDS_OR_VALUES")
	}
	if ValidateFileConfig(cfg) != nil {
		return fail("INVALID_PARAMETERS")
	}
	sum := sha256.Sum256(raw)
	id := hex.EncodeToString(sum[:])
	size := len(raw)
	e := configEvidence()
	e.Status = "LOADED"
	e.Available = true
	e.FilePresent = &present
	e.SourceSHA256 = &id
	e.SourceBytes = &size
	e.LegacyUnversioned = legacy
	e.RelativeStorageRoot = !filepath.IsAbs(cfg.BaseDir())
	_, hasLegacyDataDir := fields["data_dir"]
	e.LegacyDataDirIgnored = hasLegacyDataDir && cfg.DataDir != "" && filepath.Clean(cfg.DataDir) != filepath.Clean(cfg.Storage.Path)
	return cfg, e, nil
}

func DefaultConfigDocument() ([]byte, error) {
	raw, err := json.Marshal(DefaultConfig())
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	fields["schema"] = json.RawMessage(`"` + ConfigFileSchema + `"`)
	b, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Explicit offline creation only. Parent must exist; existing files, partial
// failed writes and unsafe paths are never overwritten or repaired.
func WriteDefaultConfigNew(path string) error {
	abs, _, err := configSafePath(path, true)
	if err != nil {
		return fmt.Errorf("AI configuration: UNSAFE_DEFAULT_DESTINATION")
	}
	raw, err := DefaultConfigDocument()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("AI configuration: DEFAULT_CREATE_FAILED")
	}
	n, writeErr := f.Write(raw)
	var syncErr error
	if writeErr == nil && n == len(raw) {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || n != len(raw) || syncErr != nil || closeErr != nil {
		return fmt.Errorf("AI configuration: DEFAULT_WRITE_FAILED")
	}
	d, err := os.Open(filepath.Dir(abs))
	if err != nil {
		return fmt.Errorf("AI configuration: DEFAULT_DIRECTORY_UNAVAILABLE")
	}
	syncErr = d.Sync()
	closeErr = d.Close()
	if syncErr != nil || closeErr != nil {
		return fmt.Errorf("AI configuration: DEFAULT_DIRECTORY_SYNC_FAILED")
	}
	return nil
}
