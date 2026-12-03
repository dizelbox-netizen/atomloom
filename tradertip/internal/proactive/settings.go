package proactive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

const SettingsMaxBytes = 1 << 20

type SettingsEvidence struct {
	Schema                 string  `json:"schema"`
	Status                 string  `json:"status"`
	Reason                 string  `json:"reason,omitempty"`
	ReadOnly               bool    `json:"readOnly"`
	Available              bool    `json:"available"`
	FilePresent            *bool   `json:"filePresent"`
	SourceSHA256           *string `json:"sourceSHA256"`
	SourceBytes            *int    `json:"sourceBytes"`
	LegacyUnversionedRules bool    `json:"legacyUnversionedRules"`
	TrainingEligible       bool    `json:"trainingEligible"`
	ExecutionAuthorized    bool    `json:"executionAuthorized"`
	ValidatedOOS           bool    `json:"validatedOOS"`
	LiveApproved           bool    `json:"liveApproved"`
}
type Settings struct {
	Config            Cfg
	Rules             *Rules
	Evidence          SettingsEvidence
	forbiddenExplicit bool
}

// SessionConfig uses the venue clock for midday closures where the engine
// requires a reviewed schedule. Any explicit policy windows remain in force.
func (s Settings) SessionConfig(reviewedSchedule bool) Cfg {
	cfg := s.Config.Clone()
	if reviewedSchedule && !s.forbiddenExplicit {
		cfg.Forbidden = defaultForbiddenWindows(true)
	}
	return cfg
}

func settingsError(reason string, present *bool) (Settings, error) {
	return Settings{Evidence: SettingsEvidence{Schema: "proactive-settings-observation-v1", Status: "REVIEW_REQUIRED", Reason: reason, ReadOnly: true, FilePresent: present}}, fmt.Errorf("proactive settings: %s", reason)
}
func readSettingsSource(path string) (raw []byte, missing bool, err error) {
	return readSettingsSourceLimit(path, SettingsMaxBytes)
}
func readSettingsSourceLimit(path string, limit int) (raw []byte, missing bool, err error) {
	abs, before, err := inspectRegistryPath(path, false)
	if err != nil {
		return nil, os.IsNotExist(err), err
	}
	if !before.Mode().IsRegular() || before.Size() > int64(limit) {
		return nil, false, fmt.Errorf("SOURCE_SIZE_OR_TYPE")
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
		return nil, false, fmt.Errorf("SOURCE_CHANGED")
	}
	raw, err = io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, false, fmt.Errorf("SOURCE_READ_FAILED")
	}
	after, e := f.Stat()
	_, named, e2 := inspectRegistryPath(abs, false)
	if e != nil || e2 != nil || !os.SameFile(before, after) || !os.SameFile(before, named) || before.Size() != int64(len(raw)) || before.Size() != after.Size() || before.Size() != named.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(named.ModTime()) {
		return nil, false, fmt.Errorf("SOURCE_CHANGED")
	}
	return raw, false, nil
}

// LoadSettings reads configuration and rules once. Missing files explicitly use
// existing builtins; any present but invalid file returns no usable settings.
// This does not grant strategy admission, risk authority or LIVE permission.
func LoadSettings(path string, on bool) (Settings, error) {
	raw, missing, err := readSettingsSource(path)
	if missing {
		present := false
		return Settings{Config: DefaultCfg(), Evidence: SettingsEvidence{Schema: "proactive-settings-observation-v1", Status: "BUILTIN_DEFAULTS", Reason: "FILE_MISSING", ReadOnly: true, Available: true, FilePresent: &present}}, nil
	}
	if err != nil {
		return settingsError("SOURCE_UNAVAILABLE_OR_UNSAFE", nil)
	}
	return DecodeSettings(raw, on)
}

func canonicalKeys(value any) map[string]bool {
	out := map[string]bool{}
	typ := reflect.TypeOf(value)
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" {
			continue
		}
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if tag == "-" {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		out[tag] = true
	}
	return out
}
func strictFields(raw []byte, allowed map[string]bool) (map[string]json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if strictjson.Check(raw) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, false
	}
	for key, v := range fields {
		if !allowed[key] || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, false
		}
	}
	return fields, true
}
func validSettingsConfig(cfg Cfg) bool {
	if !validRuntimeConfig(cfg) || MCSettingsIssue(cfg) != "" || cfg.MCMaxPStop > 1 {
		return false
	}
	v := reflect.ValueOf(cfg)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Float64 && f.Float() < 0 || f.Kind() == reflect.Int && f.Int() < 0 {
			return false
		}
	}
	return cfg.BranchCap <= 4096 && cfg.HoldBars <= 4096 && cfg.PullLook <= 65536 && cfg.NodeBins <= 65536
}

// DecodeSettings accepts the documented combined legacy file, but not research
// candidates, duplicate aliases, unknown/null keys or invalid numeric values.
func DecodeSettings(raw []byte, on bool) (Settings, error) {
	present := true
	fail := func(reason string) (Settings, error) { return settingsError(reason, &present) }
	if len(raw) == 0 || len(raw) > SettingsMaxBytes {
		return fail("DOCUMENT_SIZE")
	}
	allowed := canonicalKeys(Cfg{})
	for _, key := range []string{"schema", "rules", "rulesBuiltAt", "note"} {
		allowed[key] = true
	}
	fields, ok := strictFields(raw, allowed)
	if !ok {
		return fail("AMBIGUOUS_OR_UNKNOWN_FIELDS")
	}
	var schema string
	if v, has := fields["schema"]; has && (json.Unmarshal(v, &schema) != nil || schema != RulesSchema) {
		return fail("UNSUPPORTED_SCHEMA")
	}
	for _, key := range []string{"rulesBuiltAt", "note"} {
		if v, has := fields[key]; has {
			var text string
			if json.Unmarshal(v, &text) != nil || len(text) > 4096 || strings.ContainsAny(text, "\r\n\x00") {
				return fail("INVALID_METADATA")
			}
		}
	}
	cfg := DefaultCfg()
	cfgRaw := map[string]json.RawMessage{}
	for key := range canonicalKeys(Cfg{}) {
		if v, has := fields[key]; has {
			cfgRaw[key] = v
		}
	}
	forbidden, forbiddenExplicit := cfgRaw["forbidden"]
	if forbiddenExplicit {
		var rows []json.RawMessage
		if json.Unmarshal(forbidden, &rows) != nil || len(rows) > 1024 {
			return fail("INVALID_FORBIDDEN_WINDOWS")
		}
		for _, row := range rows {
			f, ok := strictFields(row, map[string]bool{"From": true, "To": true, "Reason": true, "from": true, "to": true, "reason": true})
			if !ok {
				return fail("INVALID_FORBIDDEN_WINDOWS")
			}
			var win ForbiddenWin
			if json.Unmarshal(row, &win) != nil || len(win.Reason) > 4096 || strings.ContainsAny(win.Reason, "\r\n\x00") {
				return fail("INVALID_FORBIDDEN_WINDOWS")
			}
			_, from := f["From"]
			_, lowerFrom := f["from"]
			_, to := f["To"]
			_, lowerTo := f["to"]
			if !(from || lowerFrom) || !(to || lowerTo) {
				return fail("INVALID_FORBIDDEN_WINDOWS")
			}
		}
	}
	encoded, _ := json.Marshal(cfgRaw)
	if json.Unmarshal(encoded, &cfg) != nil || !validSettingsConfig(cfg) {
		return fail("INVALID_CONFIGURATION")
	}
	var rules *Rules
	if value, has := fields["rules"]; has {
		var rows []json.RawMessage
		if json.Unmarshal(value, &rows) != nil || rows == nil || len(rows) > 1024 {
			return fail("INVALID_RULES")
		}
		rules = &Rules{Schema: RulesSchema, Rules: []Rule{}, enabled: map[string]bool{}}
		seen := map[string]bool{}
		for _, row := range rows {
			if _, ok := strictFields(row, canonicalKeys(Rule{})); !ok {
				return fail("INVALID_RULE_FIELDS")
			}
			var rule Rule
			if json.Unmarshal(row, &rule) != nil || rule.Name == "" || len(rule.Name) > 256 || strings.ContainsAny(rule.Name, "\r\n\x00") || len(rule.State) > 64 || rule.Horizon < 0 || !runtimeFinite(rule.ScalePct) || rule.ScalePct < 0 || rule.ScalePct > 1 || seen[rule.Name] {
				return fail("INVALID_RULE")
			}
			switch rule.Action {
			case "exit", "exit_partial", "hold", "tighten_stop":
			default:
				return fail("INVALID_RULE_ACTION")
			}
			if rule.Action == "exit_partial" && (rule.ScalePct <= 0 || rule.ScalePct >= 1) {
				return fail("INVALID_RULE_SCALE")
			}
			seen[rule.Name] = true
			rules.Rules = append(rules.Rules, rule)
			rules.enabled[rule.Name] = on
		}
		if value, has := fields["note"]; has {
			_ = json.Unmarshal(value, &rules.Note)
		}
	}
	digest := sha256.Sum256(raw)
	id := hex.EncodeToString(digest[:])
	size := len(raw)
	return Settings{Config: cfg, Rules: rules, forbiddenExplicit: forbiddenExplicit, Evidence: SettingsEvidence{Schema: "proactive-settings-observation-v1", Status: "LOADED", ReadOnly: true, Available: true, FilePresent: &present, SourceSHA256: &id, SourceBytes: &size, LegacyUnversionedRules: rules != nil && schema == ""}}, nil
}
