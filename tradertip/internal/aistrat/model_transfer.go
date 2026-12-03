package aistrat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const ModelTransferSchema = "ai-model-store-bundle-v1"

type modelTransferFile struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type ModelStoreIdentity struct {
	Mode                     string   `json:"mode"`
	ID                       string   `json:"id"`
	Activated                bool     `json:"activated"`
	RetainedVersions         int      `json:"retainedVersions"`
	UnavailableLegacyParents []string `json:"unavailableLegacyParents"`
}
type modelTransferManifest struct {
	Schema                string                       `json:"schema"`
	Scope                 string                       `json:"scope"`
	Config                json.RawMessage              `json:"config"`
	Training              ModelStoreIdentity           `json:"training"`
	Forecast              ModelStoreIdentity           `json:"forecast"`
	Files                 map[string]modelTransferFile `json:"files"`
	TrainingEligible      bool                         `json:"trainingEligible"`
	ExecutionAuthorized   bool                         `json:"executionAuthorized"`
	ValidatedOOS          bool                         `json:"validatedOOS"`
	LiveApproved          bool                         `json:"liveApproved"`
	WholePlatformMigrated bool                         `json:"wholePlatformMigrated"`
}
type ModelTransferReceipt struct {
	Schema                     string             `json:"schema"`
	Status                     string             `json:"status"`
	Scope                      string             `json:"scope"`
	ManifestSHA256             string             `json:"manifestSHA256"`
	Files                      int                `json:"files"`
	Bytes                      int64              `json:"bytes"`
	Training                   ModelStoreIdentity `json:"training"`
	Forecast                   ModelStoreIdentity `json:"forecast"`
	CurrentModelStoresVerified bool               `json:"currentModelStoresVerified"`
	CompletePriorHistoryProven bool               `json:"completePriorHistoryProven"`
	TrainingEligible           bool               `json:"trainingEligible"`
	ExecutionAuthorized        bool               `json:"executionAuthorized"`
	ValidatedOOS               bool               `json:"validatedOOS"`
	LiveApproved               bool               `json:"liveApproved"`
	WholePlatformMigrated      bool               `json:"wholePlatformMigrated"`
}

func transferFailure(reason string) error { return fmt.Errorf("model store transfer: %s", reason) }
func transferReceipt(m modelTransferManifest, pin, status string) ModelTransferReceipt {
	r := ModelTransferReceipt{Schema: ModelTransferSchema, Status: status, Scope: m.Scope, ManifestSHA256: pin, Files: len(m.Files), Training: m.Training, Forecast: m.Forecast, CurrentModelStoresVerified: true}
	for _, file := range m.Files {
		r.Bytes += file.Bytes
	}
	return r
}

// ExportModelStoreBundle copies only model-store closure to a NEW directory.
// Offline assertion is explicit, source bytes/heads are checked again after
// copy, and the canonical manifest is written last. Failure never deletes or
// repairs the source or a partial destination. This never installs a model.
func ExportModelStoreBundle(cfg Config, destination string, sourceIsOffline bool) (ModelTransferReceipt, error) {
	return exportModelStoreBundle(cfg, destination, sourceIsOffline, nil)
}

// The private hook permits a deterministic concurrent-source mutation test.
// No callback capability is exposed through configuration or the CLI.
func exportModelStoreBundle(cfg Config, destination string, sourceIsOffline bool, afterCopy func()) (ModelTransferReceipt, error) {
	if !sourceIsOffline {
		return ModelTransferReceipt{}, transferFailure("EXPLICIT_OFFLINE_SOURCE_REQUIRED")
	}
	source, info, err := configSafePath(cfg.BaseDir(), false)
	if err != nil || !info.IsDir() {
		return ModelTransferReceipt{}, transferFailure("SOURCE_ROOT_UNAVAILABLE")
	}
	target, existing, err := configSafePath(destination, true)
	if err != nil || existing != nil {
		return ModelTransferReceipt{}, transferFailure("NEW_SAFE_DESTINATION_REQUIRED")
	}
	if !modelTransferDisjoint(source, target) {
		return ModelTransferReceipt{}, transferFailure("SOURCE_DESTINATION_NOT_DISJOINT")
	}
	_, parent, err := configSafePath(filepath.Dir(target), false)
	if err != nil || !parent.IsDir() {
		return ModelTransferReceipt{}, transferFailure("DESTINATION_PARENT_REQUIRED")
	}
	plan, err := planModelTransfer(cfg)
	if err != nil {
		return ModelTransferReceipt{}, transferFailure("SOURCE_STORE_INVALID_OR_OVER_BUDGET")
	}
	raw, err := json.Marshal(plan.manifest)
	if err != nil || int64(len(raw)) > modelTransferManifestMax {
		return ModelTransferReceipt{}, transferFailure("MANIFEST_BUDGET")
	}
	if err := os.Mkdir(target, 0700); err != nil {
		return ModelTransferReceipt{}, transferFailure("DESTINATION_CREATE_FAILED")
	}
	root := filepath.Join(target, "model-root")
	if err := trainingMkdir(root); err != nil {
		return ModelTransferReceipt{}, transferFailure("DESTINATION_DIRECTORY_FAILED")
	}
	names := make([]string, 0, len(plan.manifest.Files))
	for name := range plan.manifest.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := modelTransferRead(source, name, trainingMaxBytes)
		expected := plan.manifest.Files[name]
		if err != nil || int64(len(data)) != expected.Bytes || trainingHash(data) != expected.SHA256 {
			return ModelTransferReceipt{}, transferFailure("SOURCE_CHANGED_DURING_COPY")
		}
		if err := modelTransferWrite(root, name, data); err != nil {
			return ModelTransferReceipt{}, transferFailure("DESTINATION_WRITE_FAILED")
		}
	}
	if afterCopy != nil {
		afterCopy()
	}
	after, err := planModelTransfer(cfg)
	if err != nil {
		return ModelTransferReceipt{}, transferFailure("SOURCE_CHANGED_DURING_COPY")
	}
	current, _ := json.Marshal(after.manifest)
	if !bytes.Equal(current, raw) {
		return ModelTransferReceipt{}, transferFailure("SOURCE_CHANGED_DURING_COPY")
	}
	if err := modelTransferWrite(target, "manifest.json", raw); err != nil {
		return ModelTransferReceipt{}, transferFailure("MANIFEST_WRITE_FAILED")
	}
	receipt, err := VerifyModelStoreBundle(target, trainingHash(raw))
	if err != nil {
		return ModelTransferReceipt{}, err
	}
	receipt.Status = "COPIED_VERIFIED_NOT_INSTALLED"
	return receipt, nil
}

func verifyModelBundleInventory(bundle string, m modelTransferManifest) error {
	expected := map[string]map[string]bool{".": {"manifest.json": false, "model-root": true}, "model-root": {}}
	for name := range m.Files {
		full := "model-root/" + name
		parts := strings.Split(full, "/")
		for i, part := range parts {
			dir := "."
			if i > 0 {
				dir = strings.Join(parts[:i], "/")
			}
			if expected[dir] == nil {
				expected[dir] = map[string]bool{}
			}
			expected[dir][part] = i < len(parts)-1
		}
	}
	for name, entries := range expected {
		p := bundle
		if name != "." {
			p = filepath.Join(bundle, filepath.FromSlash(name))
		}
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return transferFailure("UNSAFE_BUNDLE_DIRECTORY")
		}
		f, err := os.Open(p)
		if err != nil {
			return transferFailure("BUNDLE_DIRECTORY_UNAVAILABLE")
		}
		opened, statErr := f.Stat()
		if statErr != nil || !os.SameFile(info, opened) {
			f.Close()
			return transferFailure("BUNDLE_DIRECTORY_CHANGED")
		}
		actual, readErr := f.ReadDir(len(entries) + 1)
		closeErr := f.Close()
		if readErr != nil && readErr != io.EOF || closeErr != nil || len(actual) != len(entries) {
			return transferFailure("UNEXPECTED_OR_MISSING_BUNDLE_MEMBER")
		}
		for _, entry := range actual {
			dir, ok := entries[entry.Name()]
			if !ok || entry.Type()&os.ModeSymlink != 0 || dir != entry.IsDir() {
				return transferFailure("UNEXPECTED_OR_UNSAFE_BUNDLE_MEMBER")
			}
		}
	}
	return nil
}

// External pin is mandatory: a rehashed but different manifest is not accepted
// as the owner's original export. Hashes establish consistency, not authorship.
func VerifyModelStoreBundle(bundle, pin string) (ModelTransferReceipt, error) {
	if !trainingDigest(pin) {
		return ModelTransferReceipt{}, transferFailure("EXTERNAL_MANIFEST_PIN_REQUIRED")
	}
	abs, info, err := configSafePath(bundle, false)
	if err != nil || !info.IsDir() {
		return ModelTransferReceipt{}, transferFailure("BUNDLE_ROOT_UNSAFE")
	}
	raw, err := modelTransferRead(abs, "manifest.json", modelTransferManifestMax)
	if err != nil || trainingHash(raw) != pin {
		return ModelTransferReceipt{}, transferFailure("MANIFEST_PIN_MISMATCH")
	}
	var m modelTransferManifest
	if trainingJSON(raw, &m) != nil || m.Schema != ModelTransferSchema || m.Scope != "OFFLINE_MODEL_STORES_ONLY" || m.Files == nil || len(m.Files) > ModelTransferMaxFiles || m.TrainingEligible || m.ExecutionAuthorized || m.ValidatedOOS || m.LiveApproved || m.WholePlatformMigrated {
		return ModelTransferReceipt{}, transferFailure("MANIFEST_INVALID_OR_AUTHORITY_PROMOTION")
	}
	canonical, _ := json.Marshal(m)
	if !bytes.Equal(canonical, raw) {
		return ModelTransferReceipt{}, transferFailure("MANIFEST_NONCANONICAL")
	}
	var cfg Config
	if trainingJSON(m.Config, &cfg) != nil {
		return ModelTransferReceipt{}, transferFailure("CONFIGURATION_INVALID")
	}
	config, _ := parameterConfigJSON(cfg)
	if !bytes.Equal(config, m.Config) {
		return ModelTransferReceipt{}, transferFailure("CONFIGURATION_NONCANONICAL")
	}
	cfg.Storage.Path = filepath.Join(abs, "model-root")
	var total int64
	for name, file := range m.Files {
		if !modelTransferMember(name) || file.Bytes < 0 || file.Bytes > trainingMaxBytes || !trainingDigest(file.SHA256) || file.Bytes > ModelTransferMaxBytes-total {
			return ModelTransferReceipt{}, transferFailure("MEMBER_REFERENCE_OR_BUDGET")
		}
		total += file.Bytes
		data, err := modelTransferRead(cfg.BaseDir(), name, trainingMaxBytes)
		if err != nil || int64(len(data)) != file.Bytes || trainingHash(data) != file.SHA256 {
			return ModelTransferReceipt{}, transferFailure("MEMBER_MISSING_CHANGED_OR_UNSAFE")
		}
	}
	if err := verifyModelBundleInventory(abs, m); err != nil {
		return ModelTransferReceipt{}, err
	}
	plan, err := planModelTransfer(cfg)
	if err != nil {
		return ModelTransferReceipt{}, transferFailure("COPIED_STORE_INVALID")
	}
	computed, _ := json.Marshal(plan.manifest)
	if !bytes.Equal(computed, raw) {
		return ModelTransferReceipt{}, transferFailure("COPIED_VERSION_OR_CLOSURE_DIFFERS")
	}
	training, err := readTrainingSnapshot(cfg)
	if err != nil || training.id != m.Training.ID {
		return ModelTransferReceipt{}, transferFailure("NATIVE_TRAINING_RESTORE_DIFFERS")
	}
	forecast, err := readForecastSnapshot(cfg)
	if err != nil || forecast.id != m.Forecast.ID {
		return ModelTransferReceipt{}, transferFailure("NATIVE_FORECAST_RESTORE_DIFFERS")
	}
	return transferReceipt(m, pin, "VERIFIED_NOT_INSTALLED"), nil
}
