package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

const configurationSchema = "execution-configuration-v1"

type configFieldRole string

const (
	configParameter  configFieldRole = "parameter"
	configRuntime    configFieldRole = "runtime_input"
	configDependency configFieldRole = "dependency"
	configObserver   configFieldRole = "observer"
)

func parameterFields(names string) map[string]configFieldRole {
	m := map[string]configFieldRole{}
	for _, name := range strings.Fields(names) {
		m[name] = configParameter
	}
	return m
}

func checkConfigContract(typ reflect.Type, roles map[string]configFieldRole) error {
	if typ.Kind() != reflect.Struct || len(roles) != typ.NumField() {
		return errors.New("configuration field contract is incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if roles[f.Name] == "" {
			return fmt.Errorf("unclassified configuration field %s", f.Name)
		}
		switch roles[f.Name] {
		case configParameter, configRuntime, configDependency, configObserver:
		default:
			return errors.New("unknown configuration field role")
		}
		if f.PkgPath != "" {
			return fmt.Errorf("private configuration field %s requires explicit snapshot", f.Name)
		}
	}
	return nil
}

// Strict value encoding intentionally ignores JSON tags: exported json:"-"
// fields are preserved. Only explicitly audited configuration types are read.
// In particular, Engine, brokers, clients and arbitrary services are rejected.
func configurationValue(v reflect.Value, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("configuration nesting limit exceeded")
	}
	if !v.IsValid() {
		return nil, nil
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return nil, nil
		}
		return configurationValue(v.Elem(), depth+1)
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.String:
		return v.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint(), nil
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("non-finite configuration value")
		}
		return f, nil
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return nil, nil
		}
		if v.Len() > 8192 {
			return nil, errors.New("configuration collection too large")
		}
		a := make([]any, v.Len())
		for i := range a {
			x, err := configurationValue(v.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = x
		}
		return a, nil
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return nil, errors.New("configuration map key must be string")
		}
		if v.IsNil() {
			return nil, nil
		}
		if v.Len() > 8192 {
			return nil, errors.New("configuration map too large")
		}
		m := map[string]any{}
		for _, k := range v.MapKeys() {
			x, err := configurationValue(v.MapIndex(k), depth+1)
			if err != nil {
				return nil, err
			}
			m[k.String()] = x
		}
		return m, nil
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return v.Interface().(time.Time).UTC().Round(0), nil
		}
		roles, ok := configurationContracts[v.Type()]
		if !ok {
			return nil, errors.New("unaudited configuration type")
		}
		if err := checkConfigContract(v.Type(), roles); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if roles[name] != configParameter {
				continue
			}
			x, err := configurationValue(v.Field(i), depth+1)
			if err != nil {
				return nil, fmt.Errorf("configuration field %s: %w", name, err)
			}
			m[name] = x
		}
		return m, nil
	default:
		return nil, errors.New("unsupported configuration value")
	}
}

type configurationSnapshot struct {
	id              string
	artifact        string
	runtimeFields   []string
	missingBindings []string
	dependencies    configurationDependencies
}

// Taken with the configuration's component flags, not by reading the mutable
// researcher again after encoding. Referenced model views are immutable.
type configurationDependencies struct {
	proactive       *proactive.Controller
	ai2             *AI2
	forecast        *forecastBuffer
	behavior        map[string]behavior.RuntimeRecord
	behaviorContext map[string]*behavior.ContextSnapshot
	ai              *aistrat.AIStrategy
	experience      *model.InferenceSnapshot
	experienceIssue string
	policy          tune.ParamProvider
	bases           tune.Bases
	adaptive        *adaptive
}

// This is a configuration inventory, not an independently released complete
// strategy profile. Keeping scope explicit prevents its hash becoming authority.
type configurationInfo struct {
	Available           bool     `json:"available"`
	ID                  string   `json:"id,omitempty"`
	Schema              string   `json:"schema"`
	Scope               string   `json:"scope"`
	EngineFields        int      `json:"engineFields"`
	RuntimeFields       []string `json:"runtimeFields,omitempty"`
	MissingBindings     []string `json:"missingBindings"`
	FullProfileReady    bool     `json:"fullProfileReady"`
	ExecutionAuthorized bool     `json:"executionAuthorized"`
	Issue               string   `json:"issue,omitempty"`
}

func (s *configurationSnapshot) Info() configurationInfo {
	info := configurationInfo{Schema: configurationSchema, Scope: "configuration_only", EngineFields: len(configurationContracts[reflect.TypeOf(EngineConfig{})])}
	if s == nil {
		info.Issue = "configuration_unavailable"
		return info
	}
	info.Available, info.ID = true, s.id
	info.RuntimeFields = append([]string(nil), s.runtimeFields...)
	info.MissingBindings = append([]string(nil), s.missingBindings...)
	return info
}

func (s *configurationSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}

func (e *Engine) captureConfiguration() (*configurationSnapshot, error) {
	if e == nil {
		return nil, errors.New("engine absent")
	}
	if err := proactive.CheckRulesSnapshotContract(); err != nil {
		return nil, err
	}
	for typ, roles := range configurationContracts {
		if err := checkConfigContract(typ, roles); err != nil {
			return nil, err
		}
	}
	if !e.mu.TryLock() {
		return nil, errors.New("configuration busy")
	}
	if !e.modelMu.TryRLock() {
		e.mu.Unlock()
		return nil, errors.New("configuration busy")
	}
	experienceOn := e.modelConfigured
	dependencies := configurationDependencies{ai: e.ai, experience: e.modelSnapshot, experienceIssue: e.modelSnapshotIssue, policy: e.tuneP, bases: engineFlagBases(e.cfg), adaptive: e.adaptiveSource()}
	dependencies.behavior, dependencies.behaviorContext = e.behaviorProfileRecordsLocked()
	dependencies.forecast = e.forecastBuf
	dependencies.ai2 = e.ai2Store
	dependencies.proactive = e.cfg.Proactive
	e.modelMu.RUnlock()
	// Static collections are owned and immutable after attachment; dynamic
	// maps below are classified and never traversed by the encoder. No JSON,
	// component locks, history reads or other I/O happen while holding e.mu.
	cfg, rules, iday, rk, cost, regime := e.cfg, e.proactiveRules, e.iday, e.rk, e.cost, e.regimeOn
	ai, adaptiveOn, tuneOn, ai2On, forecastOn := e.ai, dependencies.adaptive != nil || e.adaptiveRequired, e.tuneP != nil || e.policyRequired, e.ai2Store != nil, e.forecastBuf != nil
	policyRequired := e.policyRequired
	adaptiveRequired := e.adaptiveRequired
	manual, short := e.manual, e.short
	e.mu.Unlock()
	if rk == nil || risk.MSK == nil {
		return nil, errors.New("risk configuration absent")
	}
	params, err := configurationValue(reflect.ValueOf(cfg), 0)
	if err != nil {
		return nil, err
	}
	root := map[string]any{"schema": configurationSchema, "engine": params, "regimeSizing": regime,
		"ownerControls":        map[string]bool{"manual": manual, "short": short},
		"safetyLatches":        map[string]bool{"tuningRequired": policyRequired, "experienceRequired": experienceOn, "adaptiveRequired": adaptiveRequired},
		"configuredComponents": map[string]bool{"adaptive": adaptiveOn, "tuning": tuneOn, "ai": ai != nil, "ai2": ai2On, "forecastBuffer": forecastOn, "experienceModel": experienceOn}}
	add := func(name string, value any) error {
		v, err := configurationValue(reflect.ValueOf(value), 0)
		if err != nil {
			return fmt.Errorf("component %s: %w", name, err)
		}
		root[name] = v
		return nil
	}
	if err := add("risk", rk.Config()); err != nil {
		return nil, err
	}
	if err := add("costs", cost); err != nil {
		return nil, err
	}
	var intradayCfg any
	if iday != nil {
		intradayCfg = iday.Config()
	}
	if err := add("intraday", intradayCfg); err != nil {
		return nil, err
	}
	if err := add("activeRules", rules.Snapshot()); err != nil {
		return nil, err
	}
	if err := add("declaredRules", cfg.ProactiveRules.Snapshot()); err != nil {
		return nil, err
	}
	if err := add("declaredProactiveConfig", cfg.ProactiveCfg); err != nil {
		return nil, err
	}
	var proactiveCfg any
	if cfg.Proactive != nil {
		proactiveCfg = cfg.Proactive.Config()
	}
	if err := add("activeProactiveConfig", proactiveCfg); err != nil {
		return nil, err
	}
	if err := add("behaviorPassports", cfg.Behavior); err != nil {
		return nil, err
	}
	if err := add("behaviorPolicy", behavior.PolicySnapshot()); err != nil {
		return nil, err
	}
	var aiCfg any
	if ai != nil {
		aiCfg = ai.Config()
	}
	if err := add("aiResearchConfig", aiCfg); err != nil {
		return nil, err
	}
	root["observerContract"] = map[string]any{"cycleRejectObserver": "engine_rejection_journal_v1", "declaredCallbackPresent": cfg.NoteReject != nil}
	_, clockOffset := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).In(risk.MSK).Zone()
	root["intradayPolicy"] = map[string]any{"timezone": risk.MSK.String(), "utcOffsetSecondsAtReference": clockOffset, "closeMinutes": intraday.DefaultCloseMinutes}
	// Parameters alone cannot describe trained dependencies, active strategies,
	// data provenance or the independent evaluation/release. No authority is
	// inferred from their presence, the content hash or a zero model count.
	missing := []string{"verified_code_identity", "strategy_definition", "data_provenance", "independent_evaluation", "full_profile_publisher"}
	if adaptiveOn {
		missing = append(missing, "adaptive_state_binding")
	}
	if tuneOn {
		missing = append(missing, "tuning_profile_binding")
	}
	if ai != nil {
		missing = append(missing, "ai_model_artifacts")
	}
	if ai2On {
		missing = append(missing, "ai2_artifacts")
	}
	if forecastOn {
		missing = append(missing, "forecast_artifact_binding")
	}
	if experienceOn {
		missing = append(missing, "experience_model_release_binding")
	}
	if cfg.Proactive != nil {
		missing = append(missing, "proactive_runtime_evidence")
	}
	if len(cfg.Behavior) > 0 {
		missing = append(missing, "behavior_artifact_binding")
	}
	var runtimeFields []string
	for name, role := range configurationContracts[reflect.TypeOf(EngineConfig{})] {
		if role == configRuntime {
			runtimeFields = append(runtimeFields, name)
		}
	}
	sort.Strings(runtimeFields)
	sort.Strings(missing)
	root["fieldRoles"] = configurationContracts[reflect.TypeOf(EngineConfig{})]
	data, err := json.Marshal(root)
	if err != nil || len(data) > 8<<20 {
		return nil, errors.New("invalid or oversized configuration snapshot")
	}
	h := sha256.Sum256(data)
	return &configurationSnapshot{id: hex.EncodeToString(h[:]), artifact: string(data), runtimeFields: runtimeFields, missingBindings: missing, dependencies: dependencies}, nil
}

func (e *Engine) configurationStatus() configurationInfo {
	s, err := e.captureConfiguration()
	if err != nil {
		info := s.Info()
		info.Issue = "configuration_unavailable"
		return info
	}
	return s.Info()
}
