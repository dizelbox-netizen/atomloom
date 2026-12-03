package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

const engineCheckpointMaxBytes = 64 << 20

func checkEngineStateVersion(version int) error {
	if version < 0 || version > 3 {
		return fmt.Errorf("unsupported engine accounting version; preserve checkpoint and use a compatible release")
	}
	return nil
}

// Bounded, regular-file read. Never follow an unexpected checkpoint symlink
// or return a partially replaced file as a usable financial snapshot.
func readEngineCheckpoint(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > engineCheckpointMaxBytes {
		return nil, fmt.Errorf("engine checkpoint is nonregular or exceeds read budget")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("engine checkpoint changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, engineCheckpointMaxBytes+1))
	finished, statErr := f.Stat()
	current, pathErr := os.Lstat(path)
	if err != nil || statErr != nil || pathErr != nil || len(raw) > engineCheckpointMaxBytes || int64(len(raw)) != opened.Size() || finished.Size() != opened.Size() || !finished.ModTime().Equal(opened.ModTime()) || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return nil, fmt.Errorf("engine checkpoint changed while reading")
	}
	return raw, nil
}

func decodeEngineCheckpoint(raw []byte) (*engineStateJSON, error) {
	bad := func() (*engineStateJSON, error) {
		return nil, fmt.Errorf("unsupported or ambiguous engine checkpoint; original file must be preserved")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || strictjson.Check(raw) != nil {
		return bad()
	}
	var state engineStateJSON
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&state) != nil {
		return bad()
	}
	if err := checkEngineStateVersion(state.AccountingVersion); err != nil {
		return nil, err
	}
	// encoding/json accepts null for scalar fields as their zero values. In a
	// checkpoint that would turn an unknown quantity/fee/risk flag into a fact.
	var shape any
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&shape) != nil || !engineStateNullShape(shape, reflect.TypeOf(state)) {
		return bad()
	}
	if state.ExecutionControl != nil {
		if state.AccountingVersion != 3 {
			return bad()
		}
		fields, ok := shape.(map[string]any)["executionControl"].(map[string]any)
		if !ok || len(fields) != 2 {
			return bad()
		}
		if _, ok := fields["manualConfirmationRequired"].(bool); !ok {
			return bad()
		}
		if validateExecutionControlState(state.ExecutionControl) != nil {
			return bad()
		}
	}
	if err := validateAccountingSafetyState(state.AccountingSafety); err != nil {
		return bad()
	}
	if err := validatePilotQuota(state.PilotQuota); err != nil {
		return bad()
	}
	if validateAccountingCheckpointOrigin(&state) != nil {
		return bad()
	}
	if !validSubmissionReceipts(&state) {
		return bad()
	}
	return &state, nil
}

func engineStateNullShape(value any, target reflect.Type) bool {
	if value == nil && (target == reflect.TypeOf((*accountingSafetyState)(nil)) ||
		target == reflect.TypeOf((*accountingCheckpointOrigin)(nil)) ||
		target == reflect.TypeOf((*executionControlState)(nil)) ||
		target == reflect.TypeOf((*pilotQuotaState)(nil))) {
		return false // explicit unknown restrictions cannot become legacy absence
	}
	if target.Kind() == reflect.Pointer {
		return value == nil || engineStateNullShape(value, target.Elem())
	}
	if value == nil {
		// Existing recovery displays a null pending row as damaged evidence
		// and latches pendingCheckpointIssue. Keep that established quarantine;
		// it is never a usable zero-share order or a writable checkpoint.
		if target == reflect.TypeOf(pendingOrderJSON{}) {
			return true
		}
		return target.Kind() == reflect.Map || target.Kind() == reflect.Slice || target.Kind() == reflect.Interface
	}
	switch target.Kind() {
	case reflect.Struct:
		fields, ok := value.(map[string]any)
		if !ok {
			return true
		} // e.g. time.Time; its decoder already checked the string
		for name, child := range fields {
			for i := 0; i < target.NumField(); i++ {
				field := target.Field(i)
				key := strings.Split(field.Tag.Get("json"), ",")[0]
				if key == "" {
					key = field.Name
				}
				if key != "-" && strings.EqualFold(key, name) && !engineStateNullShape(child, field.Type) {
					return false
				}
			}
		}
	case reflect.Map:
		if fields, ok := value.(map[string]any); ok {
			for _, child := range fields {
				if !engineStateNullShape(child, target.Elem()) {
					return false
				}
			}
		}
	case reflect.Slice, reflect.Array:
		if elements, ok := value.([]any); ok {
			for _, child := range elements {
				if !engineStateNullShape(child, target.Elem()) {
					return false
				}
			}
		}
	}
	return true
}
