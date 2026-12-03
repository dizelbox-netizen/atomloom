package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const ModelTransferMaxBytes int64 = 1 << 30
const ModelTransferMaxFiles = 50000
const ModelTransferMaxVersions = 4096
const modelTransferManifestMax int64 = 16 << 20

func modelTransferDirectory(name string) bool {
	if name == "labeled" || name == "models" || name == "training-store" || name == "forecast-store" || name == "training-store/objects" || name == "forecast-store/objects" {
		return true
	}
	p := strings.Split(name, "/")
	if len(p) == 3 && (p[0] == "training-store" || p[0] == "forecast-store") && p[1] == "objects" {
		return len(p[2]) == 2 && trainingDigest(strings.Repeat(p[2], 32))
	}
	if p[0] != "labeled" || len(p) < 2 || len(p) > 4 {
		return false
	}
	for i, part := range p[1:] {
		n := 2
		if i == 0 {
			n = 4
		}
		if len(part) != n {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	if len(p) >= 3 && (p[2] < "01" || p[2] > "12") {
		return false
	}
	if len(p) == 4 {
		_, err := time.Parse("2006-01-02", strings.Join(p[1:], "-"))
		return err == nil
	}
	return true
}

type modelTransferPlan struct {
	root     string
	cfg      Config
	manifest modelTransferManifest
	total    int64
	entries  int
}

func (p *modelTransferPlan) add(name string) ([]byte, error) {
	if !modelTransferMember(name) {
		return nil, fmt.Errorf("UNRECOGNIZED_MEMBER")
	}
	raw, err := modelTransferRead(p.root, name, trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if prior, has := p.manifest.Files[name]; has {
		if prior.SHA256 != trainingHash(raw) || prior.Bytes != int64(len(raw)) {
			return nil, fmt.Errorf("SOURCE_CHANGED")
		}
		return raw, nil
	}
	if len(p.manifest.Files) >= ModelTransferMaxFiles || p.total+int64(len(raw)) > ModelTransferMaxBytes {
		return nil, fmt.Errorf("TRANSFER_BUDGET")
	}
	p.total += int64(len(raw))
	p.manifest.Files[name] = modelTransferFile{int64(len(raw)), trainingHash(raw)}
	return raw, nil
}
func (p *modelTransferPlan) optional(name string) ([]byte, bool, error) {
	info, err := modelTransferInfo(p.root, name, true)
	if err != nil {
		return nil, false, err
	}
	if info == nil {
		return nil, false, nil
	}
	raw, err := p.add(name)
	return raw, true, err
}

// A bounded whitelist walker never opens unrecognized entries or descends into
// unrelated directories. A .covered label marker is a recognized data member.
func (p *modelTransferPlan) labels(relative string, m *trainingManifest) error {
	info, err := modelTransferInfo(p.root, relative, true)
	if err != nil {
		return err
	}
	if info == nil {
		return nil
	}
	if !info.IsDir() {
		return fmt.Errorf("LEGACY_LABEL_DIRECTORY")
	}
	f, err := os.Open(filepath.Join(p.root, filepath.FromSlash(relative)))
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		entries, readErr := f.ReadDir(128)
		for _, entry := range entries {
			p.entries++
			if p.entries > 100000 {
				return fmt.Errorf("LEGACY_ENTRY_BUDGET")
			}
			name := relative + "/" + entry.Name()
			if entry.IsDir() && modelTransferDirectory(name) {
				if err := p.labels(name, m); err != nil {
					return err
				}
				continue
			}
			if !modelTransferMember(name) {
				continue
			}
			raw, err := p.add(name)
			if err != nil {
				return err
			}
			m.Files[strings.TrimPrefix(name, "labeled/")] = trainingHash(raw)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	return nil
}
func (p *modelTransferPlan) validateClassifier(id string, legacy bool) error {
	if id == "" {
		return nil
	}
	name := "models/model.json"
	if !legacy {
		name = "training-store/objects/" + id[:2] + "/" + id
	}
	raw, err := p.add(name)
	if err != nil {
		return err
	}
	if trainingHash(raw) != id {
		return fmt.Errorf("MODEL_CHECKSUM")
	}
	m := NewTradingModel(p.cfg.Model, FeatureDim(p.cfg))
	if err := m.loadModelBytes(raw); err != nil {
		return fmt.Errorf("CLASSIFIER_INVALID")
	}
	if m.fit != nil && m.fit.RawInputsFileCount != 0 {
		ref := m.fit.rawInputReference()
		id := ref.RawInputsSHA256
		receipt, err := p.add("training-store/objects/" + id[:2] + "/" + id)
		if err != nil {
			return fmt.Errorf("CLASSIFIER_RAW_RECEIPT_UNAVAILABLE: %w", err)
		}
		if _, err := ref.decode(context.Background(), receipt); err != nil {
			return fmt.Errorf("CLASSIFIER_RAW_RECEIPT_INVALID: %w", err)
		}
	}
	return nil
}
func (p *modelTransferPlan) trainingVersion(id string, seen map[string]bool) error {
	if seen[id] {
		return nil
	}
	if len(seen) >= ModelTransferMaxVersions {
		return fmt.Errorf("VERSION_BUDGET")
	}
	seen[id] = true
	digest := strings.TrimPrefix(id, "legacy:")
	if !trainingDigest(digest) {
		return fmt.Errorf("TRAINING_PARENT")
	}
	name := "training-store/objects/" + digest[:2] + "/" + digest
	raw, found, err := p.optional(name)
	if err != nil {
		return err
	}
	if !found && strings.HasPrefix(id, "legacy:") {
		p.manifest.Training.UnavailableLegacyParents = append(p.manifest.Training.UnavailableLegacyParents, id)
		return nil
	}
	if !found || trainingHash(raw) != digest {
		return fmt.Errorf("TRAINING_MANIFEST_MISSING_OR_HASH")
	}
	var m trainingManifest
	if trainingJSON(raw, &m) != nil || m.Version != 1 || m.Files == nil || len(m.Files) > 500000 || m.Parent != "" && !trainingDigest(strings.TrimPrefix(m.Parent, "legacy:")) || m.Model != "" && !trainingDigest(m.Model) {
		return fmt.Errorf("TRAINING_MANIFEST_INVALID")
	}
	for key, file := range m.Files {
		if !trainingKey(key) || !trainingDigest(file) {
			return fmt.Errorf("TRAINING_REFERENCE")
		}
		raw, err := p.add("training-store/objects/" + file[:2] + "/" + file)
		if err != nil {
			return err
		}
		if trainingHash(raw) != file {
			return fmt.Errorf("TRAINING_OBJECT_HASH")
		}
	}
	if err := p.validateClassifier(m.Model, false); err != nil {
		return err
	}
	p.manifest.Training.RetainedVersions++
	if m.Parent != "" {
		return p.trainingVersion(m.Parent, seen)
	}
	return nil
}
func (p *modelTransferPlan) training() error {
	marker, marked, err := p.optional("training-store/activated.json")
	if err != nil {
		return err
	}
	if marked && !bytes.Equal(marker, []byte(`{"version":1}`)) {
		return fmt.Errorf("TRAINING_ACTIVATION_INVALID")
	}
	p.manifest.Training.Activated = marked
	head, versioned, err := p.optional("training-store/current.json")
	if err != nil {
		return err
	}
	if !versioned {
		if marked {
			return fmt.Errorf("ACTIVATED_TRAINING_HEAD_MISSING")
		}
		m := trainingManifest{Version: 1, Files: map[string]string{}}
		if err := p.labels("labeled", &m); err != nil {
			return err
		}
		if raw, has, err := p.optional("models/model.json"); err != nil {
			return err
		} else if has {
			m.Model = trainingHash(raw)
			if err := p.validateClassifier(m.Model, true); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(m)
		p.manifest.Training.Mode = "LEGACY"
		p.manifest.Training.ID = "legacy:" + trainingHash(raw)
		return nil
	}
	var h trainingHead
	if trainingJSON(head, &h) != nil || h.Version != 1 || !trainingDigest(h.Manifest) {
		return fmt.Errorf("TRAINING_HEAD_INVALID")
	}
	if _, err := readTrainingSnapshot(p.cfg); err != nil {
		return fmt.Errorf("NATIVE_TRAINING_SOURCE_INVALID")
	}
	p.manifest.Training.Mode = "VERSIONED"
	p.manifest.Training.ID = h.Manifest
	return p.trainingVersion(h.Manifest, map[string]bool{})
}
func (p *modelTransferPlan) forecastVersion(id string, seen map[string]bool) error {
	if seen[id] {
		return nil
	}
	if len(seen) >= ModelTransferMaxVersions {
		return fmt.Errorf("VERSION_BUDGET")
	}
	seen[id] = true
	digest := strings.TrimPrefix(id, "legacy:")
	if !trainingDigest(digest) {
		return fmt.Errorf("FORECAST_PARENT")
	}
	name := "forecast-store/objects/" + digest[:2] + "/" + digest
	raw, found, err := p.optional(name)
	if err != nil {
		return err
	}
	if !found && strings.HasPrefix(id, "legacy:") {
		p.manifest.Forecast.UnavailableLegacyParents = append(p.manifest.Forecast.UnavailableLegacyParents, id)
		return nil
	}
	if !found || trainingHash(raw) != digest {
		return fmt.Errorf("FORECAST_MANIFEST_MISSING_OR_HASH")
	}
	var m forecastManifest
	if trainingJSON(raw, &m) != nil || m.Version != 1 || m.Interval != p.cfg.AnalysisIntervalMin || m.Parent != "" && !trainingDigest(strings.TrimPrefix(m.Parent, "legacy:")) {
		return fmt.Errorf("FORECAST_MANIFEST_INVALID")
	}
	canonical, _ := json.Marshal(m)
	if !bytes.Equal(canonical, raw) {
		return fmt.Errorf("FORECAST_MANIFEST_NONCANONICAL")
	}
	v := &forecastSnapshot{cfg: p.cfg, manifest: m}
	if err := v.readComponents(func(file string) ([]byte, error) {
		if !trainingDigest(file) {
			return nil, fmt.Errorf("FORECAST_REFERENCE")
		}
		raw, err := p.add("forecast-store/objects/" + file[:2] + "/" + file)
		if err != nil {
			return nil, err
		}
		if trainingHash(raw) != file {
			return nil, fmt.Errorf("FORECAST_OBJECT_HASH")
		}
		return raw, nil
	}); err != nil {
		return err
	}

	p.manifest.Forecast.RetainedVersions++
	if m.Parent != "" {
		return p.forecastVersion(m.Parent, seen)
	}
	return nil
}
func (p *modelTransferPlan) forecast() error {
	marker, marked, err := p.optional("forecast-store/activated.json")
	if err != nil {
		return err
	}
	if marked && !bytes.Equal(marker, []byte(`{"version":1}`)) {
		return fmt.Errorf("FORECAST_ACTIVATION_INVALID")
	}
	p.manifest.Forecast.Activated = marked
	head, versioned, err := p.optional("forecast-store/current.json")
	if err != nil {
		return err
	}
	if !versioned {
		if marked {
			return fmt.Errorf("ACTIVATED_FORECAST_HEAD_MISSING")
		}
		m := forecastManifest{Version: 1, Interval: p.cfg.AnalysisIntervalMin}
		objects := map[string][]byte{}
		for i, name := range []string{forecastModelFile, "forecast_calib.json", "shape_calib.json"} {
			raw, has, err := p.optional("models/" + name)
			if err != nil {
				return err
			}
			if !has {
				continue
			}
			id := trainingHash(raw)
			objects[id] = raw
			switch i {
			case 0:
				m.Network = id
			case 1:
				m.NetworkCalibration = id
			case 2:
				m.ShapeCalibration = id
			}
		}
		v := &forecastSnapshot{cfg: p.cfg, manifest: m}
		if err := v.readComponents(func(id string) ([]byte, error) { return objects[id], nil }); err != nil {
			return err
		}
		raw, _ := json.Marshal(m)
		p.manifest.Forecast.Mode = "LEGACY"
		p.manifest.Forecast.ID = "legacy:" + trainingHash(raw)
		return nil
	}
	var h trainingHead
	if trainingJSON(head, &h) != nil || h.Version != 1 || !trainingDigest(h.Manifest) {
		return fmt.Errorf("FORECAST_HEAD_INVALID")
	}
	if _, err := readForecastSnapshot(p.cfg); err != nil {
		return fmt.Errorf("NATIVE_FORECAST_SOURCE_INVALID")
	}
	p.manifest.Forecast.Mode = "VERSIONED"
	p.manifest.Forecast.ID = h.Manifest
	return p.forecastVersion(h.Manifest, map[string]bool{})
}
func planModelTransfer(cfg Config) (*modelTransferPlan, error) {
	if ValidateFileConfig(cfg) != nil {
		return nil, fmt.Errorf("CONFIG_INVALID")
	}
	root, info, err := configSafePath(cfg.BaseDir(), false)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("SOURCE_ROOT_UNAVAILABLE")
	}
	cfg = cfg.Clone()
	cfg.Storage.Path = root
	// Unlike an execution snapshot, relocation identity excludes storage paths.
	// Preserve the original Config untouched; only the manifest copy is neutral.
	neutral := cfg.Clone()
	neutral.Storage.Path = ""
	neutral.DataDir = ""
	raw, err := parameterConfigJSON(neutral)
	if err != nil {
		return nil, err
	}
	p := &modelTransferPlan{root: root, cfg: cfg, manifest: modelTransferManifest{Schema: ModelTransferSchema, Scope: "OFFLINE_MODEL_STORES_ONLY", Config: raw, Files: map[string]modelTransferFile{}}}
	if err := p.training(); err != nil {
		return nil, err
	}
	if err := p.forecast(); err != nil {
		return nil, err
	}
	sort.Strings(p.manifest.Training.UnavailableLegacyParents)
	sort.Strings(p.manifest.Forecast.UnavailableLegacyParents)
	return p, nil
}
