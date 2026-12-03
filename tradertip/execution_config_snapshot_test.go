package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

func mustConfiguration(t *testing.T, e *Engine) *configurationSnapshot {
	t.Helper()
	s, err := e.captureConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConfigurationContractsCoverEveryCurrentField(t *testing.T) {
	for typ, roles := range configurationContracts {
		if err := checkConfigContract(typ, roles); err != nil {
			t.Fatal(typ, err)
		}
	}
	roles := configurationContracts[reflect.TypeOf(EngineConfig{})]
	for name, role := range roles {
		if name == "NoteReject" && role != configObserver {
			t.Fatal("callback became a parameter")
		}
	}
}

func TestConfigurationRejectsUnknownFieldsTypesAndValues(t *testing.T) {
	typ := reflect.TypeOf(struct{ Known, Added int }{})
	if checkConfigContract(typ, parameterFields("Known")) == nil {
		t.Fatal("new field silently omitted")
	}
	if checkConfigContract(reflect.TypeOf(struct{ Known int }{}), map[string]configFieldRole{"Known": "unknown"}) == nil {
		t.Fatal("unknown role silently omitted")
	}
	type untrusted struct{ PrivateMarker string }
	if _, err := configurationValue(reflect.ValueOf(untrusted{PrivateMarker: "PRIVATE_SENTINEL"}), 0); err == nil || strings.Contains(err.Error(), "PRIVATE_SENTINEL") {
		t.Fatal("unknown type was inspected or leaked", err)
	}
	for _, v := range []any{math.NaN(), math.Inf(1), map[int]string{1: "x"}, func() {}} {
		if _, err := configurationValue(reflect.ValueOf(v), 0); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	e := NewEngine(EngineConfig{MaxShare: math.NaN()}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	if _, err := e.captureConfiguration(); err == nil {
		t.Fatal("invalid engine parameter acquired an identity")
	}
}

func TestConfigurationIdentityIncludesEveryScalarParameter(t *testing.T) {
	base := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	id := mustConfiguration(t, base).Info().ID
	for name, role := range configurationContracts[reflect.TypeOf(EngineConfig{})] {
		if role != configParameter {
			continue
		}
		cfg := EngineConfig{}
		field := reflect.ValueOf(&cfg).Elem().FieldByName(name)
		switch field.Kind() {
		case reflect.Bool:
			field.SetBool(true)
		case reflect.Int, reflect.Int64:
			field.SetInt(1)
		case reflect.Float64:
			field.SetFloat(.1)
		case reflect.String:
			field.SetString("changed")
		default:
			t.Fatal("parameter type requires explicit sensitivity test", name, field.Kind())
		}
		e := NewEngine(cfg, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
		if mustConfiguration(t, e).Info().ID == id {
			t.Fatal("parameter absent from identity", name)
		}
	}
}

func TestConfigurationSeparatesRuntimeStateFromParameters(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	before := mustConfiguration(t, e)
	e.mu.Lock()
	e.cfg.ProactBranches = map[string]string{"SBER": "new-position"}
	e.cfg.ProactExits = map[string]*proactive.EntryExit{"SBER": proactiveExitActionFixture(t, proactiveRuntimeAt()).ProactExit}
	e.cfg.ProactiveScaled = map[string]bool{"SBER": true}
	e.cfg.ProactivePeak = map[string]float64{"SBER": 101}
	e.cfg.BehaviorPriors = map[string]behavior.Prior{"SBER": {VetoLong: true}}
	e.cfg.ActiveLongOrders, e.cfg.ActiveShortOrders = 3, 2
	e.cfg.BlockedTickers = map[string]bool{"SBER": true}
	e.mu.Unlock()
	after := mustConfiguration(t, e)
	if before.Info().ID != after.Info().ID || len(after.Info().RuntimeFields) != 8 {
		t.Fatal("runtime inputs were mixed into the release parameters")
	}
	var raw map[string]any
	if err := json.Unmarshal(after.Artifact(), &raw); err != nil {
		t.Fatal(err)
	}
	params := raw["engine"].(map[string]any)
	for _, name := range after.Info().RuntimeFields {
		if _, ok := params[name]; ok {
			t.Fatal("runtime value masquerades as a static parameter", name)
		}
	}
}

func TestConfigurationIncludesEffectiveRuleActivation(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	r := &proactive.Rules{Schema: proactive.RulesSchema, Rules: []proactive.Rule{{Name: "S2_scale_out", Action: "exit_partial", ScalePct: .5, Enabled: true}}}
	e.SetProactiveRules(r)
	disabled := mustConfiguration(t, e)
	r.Enable("S2_scale_out")
	r.Enable("not-in-file")
	e.SetProactiveRules(r)
	enabled := mustConfiguration(t, e)
	if disabled.Info().ID == enabled.Info().ID {
		t.Fatal("hidden activation map was lost")
	}
	var doc map[string]any
	_ = json.Unmarshal(enabled.Artifact(), &doc)
	flags := doc["activeRules"].(map[string]any)["Enabled"].(map[string]any)
	if flags["S2_scale_out"] != true || flags["not-in-file"] != true {
		t.Fatal("effective activation is incomplete", flags)
	}
}

func TestConfigurationCapturesActualBehaviorPolicyAndDescriptiveBounds(t *testing.T) {
	passport := &behavior.StockBehavior{Ticker: "SBER", Gaps: []behavior.GapStat{{Lo: -2, Hi: -1, N: 100, Mean: 1}}}
	e := NewEngine(EngineConfig{Behavior: map[string]*behavior.StockBehavior{"SBER": passport}}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	before := mustConfiguration(t, e)
	var raw map[string]any
	_ = json.Unmarshal(before.Artifact(), &raw)
	gap := raw["behaviorPassports"].(map[string]any)["SBER"].(map[string]any)["Gaps"].([]any)[0].(map[string]any)
	if gap["Lo"] != float64(-2) || gap["Hi"] != float64(-1) {
		t.Fatal("JSON-omitted descriptive bounds were lost")
	}
	if len(raw["behaviorPolicy"].(map[string]any)["gapBounds"].([]any)) != 8 {
		t.Fatal("actual classifier bounds missing")
	}
	passport.Gaps[0].Lo = -3
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": passport})
	if mustConfiguration(t, e).Info().ID == before.Info().ID {
		t.Fatal("changed passport was not identified")
	}
}

func TestConfigurationIncludesRiskCostsSessionAndControllerParameters(t *testing.T) {
	id := func(e *Engine) string { return mustConfiguration(t, e).Info().ID }
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	base := id(e)
	rc := risk.DefaultConfig()
	rc.MaxPosShare = .04
	if id(NewEngine(EngineConfig{}, &fakeBroker{}, nil, risk.New(rc), execution.CostModel{}, false)) == base {
		t.Fatal("risk config omitted")
	}
	if id(NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{CommissionPct: .001}, false)) == base {
		t.Fatal("cost model omitted")
	}
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	withSession := id(e)
	if withSession == base {
		t.Fatal("intraday policy omitted")
	}
	pc := proactive.DefaultCfg()
	pc.Enabled = true
	e = NewEngine(EngineConfig{Proactive: proactive.New(pc), ProactiveCfg: &pc}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	before := id(e)
	pc.Forbidden[0].To++
	e2 := NewEngine(EngineConfig{Proactive: proactive.New(pc), ProactiveCfg: &pc}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	if id(e2) == before {
		t.Fatal("controller window omitted")
	}
}

func TestConfigurationArtifactAndMetadataHaveNoMutableAliases(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	s := mustConfiguration(t, e)
	data := s.Artifact()
	h := sha256.Sum256(data)
	if s.Info().ID != hex.EncodeToString(h[:]) {
		t.Fatal("identity does not bind exact artifact")
	}
	data[0] = '!'
	info := s.Info()
	info.RuntimeFields[0] = "changed"
	info.MissingBindings[0] = "changed"
	if s.Artifact()[0] == '!' || s.Info().RuntimeFields[0] == "changed" || s.Info().MissingBindings[0] == "changed" {
		t.Fatal("snapshot memory exposed")
	}
	if s.Info().FullProfileReady || s.Info().ExecutionAuthorized || s.Info().Scope != "configuration_only" {
		t.Fatal("configuration hash granted release authority")
	}
}

func TestConfigurationReadDoesNotWaitForBusyEngine(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.mu.Lock()
	_, err := e.captureConfiguration()
	e.mu.Unlock()
	if err == nil {
		t.Fatal("busy engine produced a misleading snapshot")
	}
	e.rk = nil
	if _, err := e.captureConfiguration(); err == nil {
		t.Fatal("missing risk configuration was accepted")
	}
}

func TestConfigurationAPIIsReadOnlyAndDoesNotExposeRawArtifacts(t *testing.T) {
	pc := proactive.DefaultCfg()
	pc.RegistryPath = "PRIVATE_PATH_SENTINEL"
	e := NewEngine(EngineConfig{ProactiveCfg: &pc}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiExecutionConfigurationHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/configuration", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "PRIVATE_PATH_SENTINEL") || strings.Contains(w.Body.String(), "artifact") {
		t.Fatal(w.Code, w.Body.String())
	}
	var info configurationInfo
	if json.Unmarshal(w.Body.Bytes(), &info) != nil || !info.Available || info.FullProfileReady || info.ExecutionAuthorized {
		t.Fatal("API overstated profile coverage", info)
	}
	w = httptest.NewRecorder()
	d.apiExecutionConfigurationHandler(w, httptest.NewRequest(http.MethodPost, "/api/execution/configuration", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodGet {
		t.Fatal("write accepted")
	}
	w = httptest.NewRecorder()
	(&dashboard{}).apiExecutionConfigurationHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/configuration", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("missing engine looks available")
	}
}

func TestConfigurationMetadataDoesNotBecomeTradeAuthority(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": {Ticker: "SBER"}})
	_ = mustConfiguration(t, e)
	// The existing research gate remains independent of this diagnostic hash.
	if err := e.checkEntryRelease(time.Now(), Action{Ticker: "SBER", IsBuy: true, AIDriven: true}); err == nil {
		t.Fatal("configuration capture bypassed the existing release gate")
	}
}

func TestConfigurationIncludesEffectiveOwnerControls(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	before := mustConfiguration(t, e).Info().ID
	e.SetManual(true)
	after := mustConfiguration(t, e)
	if after.Info().ID == before {
		t.Fatal("effective manual control omitted")
	}
	var doc map[string]any
	_ = json.Unmarshal(after.Artifact(), &doc)
	if doc["ownerControls"].(map[string]any)["manual"] != true || doc["engine"].(map[string]any)["Manual"] != false {
		t.Fatal("initial and effective controls were conflated")
	}
}

func TestConfigurationConcurrentOwnedRuleAndPassportReplacement(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	r := &proactive.Rules{Schema: proactive.RulesSchema, Rules: []proactive.Rule{{Name: "S2_scale_out", Action: "exit_partial", ScalePct: .5}}}
	passports := map[string]*behavior.StockBehavior{"SBER": {Ticker: "SBER", Gaps: []behavior.GapStat{{Lo: -2, Hi: -1}}}}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			e.SetProactiveRules(r)
			e.SetBehavior(passports)
			e.SetManual(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			s, err := e.captureConfiguration()
			if err != nil {
				if err.Error() != "configuration busy" {
					t.Error(err)
				}
				continue
			}
			if !s.Info().Available {
				t.Error("captured snapshot unavailable")
			}
		}
	}()
	wg.Wait()
	_ = mustConfiguration(t, e)
}
