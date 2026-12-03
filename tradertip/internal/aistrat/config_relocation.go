package aistrat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

type ConfigRelocation struct {
	Schema                          string `json:"schema"`
	Status                          string `json:"status"`
	SourceSHA256                    string `json:"sourceSHA256"`
	RelocatedSourceSHA256           string `json:"relocatedSourceSHA256"`
	OriginalConfigurationSHA256     string `json:"originalConfigurationSHA256"`
	RelocatedConfigurationSHA256    string `json:"relocatedConfigurationSHA256"`
	ModelStoreConfigurationSHA256   string `json:"modelStoreConfigurationSHA256"`
	StorageSelectorChanged          bool   `json:"storageSelectorChanged"`
	HistoricalExecutionIDsRewritten bool   `json:"historicalExecutionIDsRewritten"`
	ReadOnly                        bool   `json:"readOnly"`
	TrainingEligible                bool   `json:"trainingEligible"`
	ExecutionAuthorized             bool   `json:"executionAuthorized"`
	ValidatedOOS                    bool   `json:"validatedOOS"`
	LiveApproved                    bool   `json:"liveApproved"`
}

// The execution artifact deliberately captures nil fields as null. The source
// configuration contract rejects null and uses omitted optional fields instead.
// Keep explicit empty lists intact; the final native decode must reproduce cfg.
func relocationSourceObject(raw []byte) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for name, value := range fields {
		value = bytes.TrimSpace(value)
		if bytes.Equal(value, []byte("null")) {
			delete(fields, name)
			continue
		}
		if len(value) > 0 && value[0] == '{' {
			nested, err := relocationSourceObject(value)
			if err != nil {
				return nil, err
			}
			fields[name], err = json.Marshal(nested)
			if err != nil {
				return nil, err
			}
		}
	}
	return fields, nil
}

// Storage relocation has its own identity. Historical execution snapshots keep
// their original path-sensitive identity and are never traversed or rewritten.
func RelocateConfigDocument(raw []byte, storageRoot string) ([]byte, ConfigRelocation, error) {
	fail := func() ([]byte, ConfigRelocation, error) {
		return nil, ConfigRelocation{}, fmt.Errorf("AI relocation: INVALID_SOURCE_OR_ROOT")
	}
	if !filepath.IsAbs(storageRoot) || filepath.Clean(storageRoot) != storageRoot {
		return fail()
	}
	if _, err := configLexicalPath(storageRoot); err != nil {
		return fail()
	}
	cfg, _, err := DecodeConfigSource(raw)
	if err != nil {
		return fail()
	}
	before, err := parameterConfigJSON(cfg)
	if err != nil {
		return fail()
	}
	changed := cfg.BaseDir() != storageRoot
	cfg.Storage.Path = storageRoot
	after, err := parameterConfigJSON(cfg)
	if err != nil {
		return fail()
	}
	neutral := cfg.Clone()
	neutral.Storage.Path = ""
	neutral.DataDir = ""
	parameters, err := parameterConfigJSON(neutral)
	if err != nil {
		return fail()
	}
	fields, err := relocationSourceObject(after)
	if err != nil {
		return fail()
	}
	fields["schema"] = json.RawMessage(`"` + ConfigFileSchema + `"`)
	encoded, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return fail()
	}
	encoded = append(encoded, '\n')
	decoded, _, err := DecodeConfigSource(encoded)
	if err != nil || !reflect.DeepEqual(decoded, cfg) {
		return fail()
	}
	return encoded, ConfigRelocation{Schema: "ai-config-storage-relocation-v1", Status: "PREPARED_NOT_ACTIVATED",
		SourceSHA256: trainingHash(raw), RelocatedSourceSHA256: trainingHash(encoded), OriginalConfigurationSHA256: trainingHash(before),
		RelocatedConfigurationSHA256: trainingHash(after), ModelStoreConfigurationSHA256: trainingHash(parameters), StorageSelectorChanged: changed}, nil
}

func CheckConfigRelocation(original, relocated []byte, storageRoot string) (ConfigRelocation, error) {
	expected, result, err := RelocateConfigDocument(original, storageRoot)
	if err != nil || !bytes.Equal(expected, relocated) {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: CONFIGURATION_DIFFERS")
	}
	result.Status = "VERIFIED_NOT_ACTIVATED"
	result.ReadOnly = true
	return result, nil
}

func ReadConfigRelocation(source, relocated, storageRoot string) (ConfigRelocation, error) {
	if source == "" || relocated == "" {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: EXPLICIT_FILES_REQUIRED")
	}
	original, missing, err := configBytes(source)
	if err != nil || missing {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: SOURCE_UNAVAILABLE")
	}
	prepared, missing, err := configBytes(relocated)
	if err != nil || missing {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: DESTINATION_UNAVAILABLE")
	}
	return CheckConfigRelocation(original, prepared, storageRoot)
}

// Explicit offline file creation. No storage directory, model, trainer, provider
// or broker is opened. Failed partial writes remain, and nothing is overwritten.
func WriteRelocatedConfigNew(source, out, storageRoot string) (ConfigRelocation, error) {
	if source == "" {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: EXPLICIT_SOURCE_REQUIRED")
	}
	original, missing, err := configBytes(source)
	if err != nil || missing {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: SOURCE_UNAVAILABLE")
	}
	prepared, result, err := RelocateConfigDocument(original, storageRoot)
	if err != nil {
		return ConfigRelocation{}, err
	}
	target, _, err := configSafePath(out, true)
	if err != nil || out == "" {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: UNSAFE_DESTINATION")
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: NEW_DESTINATION_REQUIRED")
	}
	n, writeErr := f.Write(prepared)
	var syncErr error
	if writeErr == nil && n == len(prepared) {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || n != len(prepared) || syncErr != nil || closeErr != nil {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: WRITE_FAILED")
	}
	d, err := os.Open(filepath.Dir(target))
	if err != nil {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: DIRECTORY_UNAVAILABLE")
	}
	syncErr = d.Sync()
	closeErr = d.Close()
	if syncErr != nil || closeErr != nil {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: DIRECTORY_SYNC_FAILED")
	}
	after, missing, err := configBytes(source)
	if err != nil || missing || !bytes.Equal(after, original) {
		return ConfigRelocation{}, fmt.Errorf("AI relocation: SOURCE_CHANGED")
	}
	result.Status = "CREATED_NOT_ACTIVATED"
	return result, nil
}
