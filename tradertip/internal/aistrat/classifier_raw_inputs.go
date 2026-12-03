package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	classifierInlineInputsMaxBytes = 1 << 20
	classifierInlineInputsMaxFiles = 100000
	classifierRawInputsMaxFiles    = 500000
)

type classifierInputReference struct {
	RawInputsSHA256    string `json:"rawInputsSHA256,omitempty"`
	RawInputsFileCount int    `json:"rawInputsFileCount,omitempty"`
}

func (r classifierInputReference) valid() bool {
	return r.RawInputsFileCount > 0 && r.RawInputsFileCount <= classifierRawInputsMaxFiles && trainingDigest(r.RawInputsSHA256)
}

func validateClassifierInputPaths(ctx context.Context, entries map[string]string) error {
	for key, hash := range entries {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if !strings.HasPrefix(key, "raw/") || !strings.HasSuffix(key, ".txt") ||
			!trainingKey(strings.TrimPrefix(key, "raw/")) || hash != "" && !trainingDigest(hash) {
			return fmt.Errorf("invalid classifier raw receipt path or hash")
		}
	}
	return nil
}

// The digest always hashes the same canonical path-to-hash map, including
// recorded absences. Large maps are stored before the model becomes reachable.
func (f *FitLineage) bindRawInputs(ctx context.Context, cfg Config, entries map[string]string) error {
	if f == nil || len(entries) == 0 {
		return nil
	}
	if len(entries) > classifierRawInputsMaxFiles {
		return fmt.Errorf("classifier raw receipt exceeds file boundary")
	}
	if err := validateClassifierInputPaths(ctx, entries); err != nil {
		return err
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if len(raw) <= classifierInlineInputsMaxBytes && len(entries) <= classifierInlineInputsMaxFiles {
		f.RawInputs, f.RawInputsSHA256, f.RawInputsFileCount = entries, trainingHash(raw), 0
		return nil
	}
	id, err := putTrainingBlobContext(ctx, cfg, raw)
	if err != nil {
		return fmt.Errorf("save classifier raw receipt: %w", err)
	}
	f.RawInputs, f.RawInputsSHA256, f.RawInputsFileCount = nil, id, len(entries)
	return nil
}

func (r classifierInputReference) decode(ctx context.Context, raw []byte) (map[string]string, error) {
	if !r.valid() || len(raw) > trainingMaxBytes || trainingHash(raw) != r.RawInputsSHA256 {
		return nil, fmt.Errorf("classifier raw receipt reference or checksum differs")
	}
	var entries map[string]string
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) != r.RawInputsFileCount {
		return nil, fmt.Errorf("classifier raw receipt entry count differs")
	}
	if err := validateClassifierInputPaths(ctx, entries); err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(entries)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("classifier raw receipt is not canonical")
	}
	return entries, nil
}

func (r classifierInputReference) read(ctx context.Context, cfg Config) ([]byte, map[string]string, error) {
	if !r.valid() {
		return nil, nil, fmt.Errorf("invalid external classifier raw receipt reference")
	}
	raw, err := trainingReadContext(ctx, trainingObject(cfg, r.RawInputsSHA256), trainingMaxBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("external classifier raw receipt unavailable: %w", err)
	}
	entries, err := r.decode(ctx, raw)
	return raw, entries, err
}

func (f *FitLineage) rawInputReference() classifierInputReference {
	return classifierInputReference{f.RawInputsSHA256, f.RawInputsFileCount}
}

func (f *FitLineage) readRawInputs(ctx context.Context, cfg Config) (map[string]string, error) {
	if f == nil {
		return nil, nil
	}
	if f.RawInputsFileCount == 0 {
		return f.RawInputs, nil
	}
	_, entries, err := f.rawInputReference().read(ctx, cfg)
	return entries, err
}

// Extract only the dependency. The weights and the remainder of the lineage
// are decoded by the ordinary model reader.
func classifierModelInputReference(raw []byte) (classifierInputReference, error) {
	if len(raw) == 0 || len(raw) > maxCoreArtifactBytes {
		return classifierInputReference{}, fmt.Errorf("classifier model file outside byte budget")
	}
	var model struct {
		Fit classifierInputReference `json:"fit"`
	}
	if err := json.Unmarshal(raw, &model); err != nil {
		return classifierInputReference{}, err
	}
	return model.Fit, nil
}

func verifyClassifierModelInputs(ctx context.Context, cfg Config, raw []byte) error {
	ref, err := classifierModelInputReference(raw)
	if err != nil || ref.RawInputsFileCount == 0 {
		return err
	}
	_, _, err = ref.read(ctx, cfg)
	return err
}

func putClassifierModelContext(ctx context.Context, cfg Config, raw []byte) (string, error) {
	if err := verifyClassifierModelInputs(ctx, cfg, raw); err != nil {
		return "", err
	}
	return putTrainingBlobContext(ctx, cfg, raw)
}

// The direct file API accepts both a standalone export under models/ and the
// path to an immutable model object returned by ModelArtifactPath.
func classifierModelFileConfig(path string) Config {
	base := filepath.Dir(path)
	objectDir := filepath.Dir(base)
	store := filepath.Dir(objectDir)
	switch {
	case filepath.Base(store) == "training-store" && filepath.Base(objectDir) == "objects":
		base = filepath.Dir(store)
	case filepath.Base(base) == "models":
		base = filepath.Dir(base)
	}
	var cfg Config
	cfg.Storage.Path = base
	return cfg
}
