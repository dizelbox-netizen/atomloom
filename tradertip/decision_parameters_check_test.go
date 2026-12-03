package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/tune"
)

func decisionParametersCode() string {
	if id := os.Getenv("TRADERTIP_DECISION_PARAMETERS_CODE_ID"); id != "" {
		return id
	}
	return decisionTestCode
}

func decisionParametersWitness(t *testing.T, args decisionArguments, provider tune.ParamProvider) []byte {
	t.Helper()
	w, err := captureDecisionEnvelope(args, decisionParametersCode(), decisionDependencies{}, provider)
	if err != nil {
		t.Fatal("fixture capture", err)
	}
	raw, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = replayDecisionEnvelope(raw, decisionParametersCode()); err != nil {
		t.Fatal("fixture must be internally valid replay", err)
	}
	return raw
}

func decisionParametersFixture(t *testing.T, costs execution.CostModel, short bool, provider tune.ParamProvider) ([]byte, decisionArguments) {
	t.Helper()
	a := decisionTestArguments()
	a.Config.MinEntryScore = .6
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg, e.cost = a.Config, costs
	e.SetShort(short)
	if provider != nil {
		e.SetParamProvider(provider)
	}
	source, err := e.captureCandidateProfileAt(a.At)
	if err != nil {
		t.Fatal(err)
	}
	a.Config.Short = short
	a.Hurdle = math.Max(1.001, 1+2*(costs.CommissionPct+costs.SpreadPct+costs.SlippagePct))
	return source.Artifact(), a
}

func TestDecisionParametersBindsActualConfigurationAndExports(t *testing.T) {
	p, args := decisionParametersFixture(t, execution.CostModel{CommissionPct: .0015}, false, nil)
	d := decisionParametersWitness(t, args, nil)
	r, err := verifyDecisionParametersBinding(p, d, decisionParametersCode())
	if err != nil {
		t.Fatal(err)
	}
	if !r.ReadOnly || r.Scope != "decision_parameters_only" || r.ParametersVerified < 100 || r.ExitHurdle != 1.003 || r.FullProfileReady || r.ValidatedOOS || r.ExecutionAuthorized || r.LiveApproved || len(r.MissingBindings) != 5 {
		t.Fatal(r)
	}
	if root := os.Getenv("TRADERTIP_DECISION_PARAMETERS_EXPORT"); root != "" {
		if err = os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		answer, _ := json.Marshal(r)
		for name, raw := range map[string][]byte{"profile.json": p, "decision.json": d, "result.json": answer} {
			if err = os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDecisionParametersRejectsEveryForeignStaticScalar(t *testing.T) {
	p, _ := decisionParametersFixture(t, execution.CostModel{CommissionPct: .0015}, false, nil)
	for name, role := range configurationContracts[reflect.TypeOf(EngineConfig{})] {
		if role != configParameter {
			continue
		}
		t.Run(name, func(t *testing.T) {
			a := decisionTestArguments()
			a.Config.MinEntryScore = .6
			field := reflect.ValueOf(&a.Config).Elem().FieldByName(name)
			switch field.Kind() {
			case reflect.Bool:
				field.SetBool(!field.Bool())
			case reflect.Int, reflect.Int64:
				field.SetInt(field.Int() + 1)
			case reflect.Float64:
				field.SetFloat(field.Float() + .01)
			case reflect.String:
				field.SetString(field.String() + "changed")
			default:
				t.Fatal("new parameter requires a sensitivity scenario", name)
			}
			d := decisionParametersWitness(t, a, nil)
			if _, err := verifyDecisionParametersBinding(p, d, decisionParametersCode()); err == nil {
				t.Fatal("foreign static parameter accepted", name)
			}
		})
	}
}

func TestDecisionParametersOwnerSideOverrideAndCostHurdle(t *testing.T) {
	for _, short := range []bool{false, true} {
		for _, costs := range []execution.CostModel{{}, {CommissionPct: .0001}, {CommissionPct: .001, SpreadPct: .002, SlippagePct: .003}} {
			p, a := decisionParametersFixture(t, costs, short, nil)
			d := decisionParametersWitness(t, a, nil)
			if _, err := verifyDecisionParametersBinding(p, d, decisionParametersCode()); err != nil {
				t.Fatal("actual owner/cost transformation refused", short, costs, err)
			}
			a.Hurdle += .0001
			d = decisionParametersWitness(t, a, nil)
			if _, err := verifyDecisionParametersBinding(p, d, decisionParametersCode()); err == nil {
				t.Fatal("foreign hurdle accepted")
			}
		}
	}
}

func TestDecisionParametersCapturedPolicyMaximumsAndUnknownProvider(t *testing.T) {
	provider := profileProvider(t, true, false)
	p, a := decisionParametersFixture(t, execution.CostModel{}, false, provider)
	d := decisionParametersWitness(t, a, provider)
	r, err := verifyDecisionParametersBinding(p, d, decisionParametersCode())
	if err != nil || r.PolicyID == "" {
		t.Fatal("captured policy maximum refused", err)
	}
	foreign := profileProvider(t, false, false)
	d = decisionParametersWitness(t, a, foreign)
	if _, err := verifyDecisionParametersBinding(p, d, decisionParametersCode()); err == nil {
		t.Fatal("lower foreign policy bases accepted")
	}
	p, a = decisionParametersFixture(t, execution.CostModel{}, false, nil)
	d = decisionParametersWitness(t, a, foreign)
	if _, err := verifyDecisionParametersBinding(p, d, decisionParametersCode()); err == nil {
		t.Fatal("uncaptured provider accepted")
	}
}

func decisionParametersChangeConfiguration(t *testing.T, p []byte, change func(map[string]json.RawMessage)) []byte {
	t.Helper()
	var profile struct {
		Components []struct{ Name, Artifact string }
	}
	if err := json.Unmarshal(p, &profile); err != nil {
		t.Fatal(err)
	}
	input := executionprofile.Input{Artifacts: map[string][]byte{}}
	for _, part := range profile.Components {
		if part.Artifact != "" {
			input.Artifacts[part.Name] = []byte(part.Artifact)
		}
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(input.Artifacts["configuration"], &config); err != nil {
		t.Fatal(err)
	}
	change(config)
	input.Artifacts["configuration"], _ = json.Marshal(config)
	source, err := executionprofile.Build(input)
	if err != nil {
		t.Fatal("negative configuration must be a structurally valid component profile", err)
	}
	return source.Artifact()
}

func TestDecisionParametersCannotReclassifyOrOmitParameters(t *testing.T) {
	p, a := decisionParametersFixture(t, execution.CostModel{}, false, nil)
	d := decisionParametersWitness(t, a, nil)
	for _, kind := range []string{"role", "missing", "null", "cost-missing", "cost-null", "cost-negative"} {
		t.Run(kind, func(t *testing.T) {
			changed := decisionParametersChangeConfiguration(t, p, func(config map[string]json.RawMessage) {
				var fields map[string]json.RawMessage
				key := "engine"
				if strings.HasPrefix(kind, "cost-") {
					key = "costs"
				}
				_ = json.Unmarshal(config[key], &fields)
				switch kind {
				case "role":
					var roles map[string]configFieldRole
					_ = json.Unmarshal(config["fieldRoles"], &roles)
					roles["MaxShare"] = configRuntime
					config["fieldRoles"], _ = json.Marshal(roles)
					delete(fields, "MaxShare")
				case "missing":
					delete(fields, "MaxShare")
				case "null":
					fields["MaxShare"] = json.RawMessage("null")
				case "cost-missing":
					delete(fields, "SpreadPct")
				case "cost-null":
					fields["SpreadPct"] = json.RawMessage("null")
				case "cost-negative":
					fields["SpreadPct"] = json.RawMessage("-0.001")
				}
				config[key], _ = json.Marshal(fields)
			})
			if _, err := verifyDecisionParametersBinding(changed, d, decisionParametersCode()); err == nil {
				t.Fatal("incomplete or reclassified configuration accepted")
			}
		})
	}
}

func TestDecisionParametersCLIRequiresExactPinsAndNoTradingFlags(t *testing.T) {
	p, a := decisionParametersFixture(t, execution.CostModel{}, false, nil)
	d := decisionParametersWitness(t, a, nil)
	dir := t.TempDir()
	pPath, dPath := filepath.Join(dir, "profile.json"), filepath.Join(dir, "decision.json")
	if err := os.WriteFile(pPath, p, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dPath, d, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--profile", pPath, "--expected-profile-sha256", researchstore.Hash(p), "--decision", dPath, "--expected-decision-sha256", researchstore.Hash(d), "--code-sha256", decisionParametersCode()}
	var out, stderr bytes.Buffer
	if err := runDecisionParametersCheck(args, &out, &stderr); err != nil || out.Len() == 0 {
		t.Fatal("pinned CLI refused", err)
	}
	wrongPin := append([]string(nil), args...)
	wrongPin[3] = strings.Repeat("c", 64)
	for _, bad := range [][]string{nil, wrongPin, append(append([]string(nil), args...), "--trade"), {"--live"}, {"--sandbox"}} {
		out.Reset()
		if err := runDecisionParametersCheck(bad, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid CLI emitted verified result")
		}
	}
}
