package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Build the fixture from actual CLI declarations. In particular, do not copy
// risk.DefaultConfig: main overrides its daily loss and per-trade defaults.
func startupRiskFixture(t *testing.T) (*flag.FlagSet, string) {
	t.Helper()
	set := flag.NewFlagSet("keyless-risk-config", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	allowed := map[string]bool{}
	for _, name := range startupRiskParameterNames {
		allowed[name] = true
	}
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 3 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := selector.X.(*ast.Ident)
		literal, scalar := call.Args[0].(*ast.BasicLit)
		if !ok || base.Name != "flag" || !scalar || literal.Kind != token.STRING {
			return true
		}
		name, _ := strconv.Unquote(literal.Value)
		if !allowed[name] {
			return true
		}
		switch selector.Sel.Name {
		case "Float64":
			value, err := strconv.ParseFloat(call.Args[1].(*ast.BasicLit).Value, 64)
			if err != nil {
				t.Fatal(err)
			}
			set.Float64(name, value, "")
		case "Int":
			value, err := strconv.Atoi(call.Args[1].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			set.Int(name, value, "")
		case "Bool":
			set.Bool(name, call.Args[1].(*ast.Ident).Name == "true", "")
		case "Duration":
			set.Duration(name, startupRiskDurationDefault(t, call.Args[1]), "")
		default:
			t.Fatalf("unexpected risk flag type: %s", selector.Sel.Name)
		}
		return true
	})
	for name := range allowed {
		if set.Lookup(name) == nil {
			t.Fatalf("CLI risk default not found: %s", name)
		}
	}
	set.Bool("live", false, "")
	set.Bool("live-confirm", false, "")
	set.Bool("sandbox", true, "")
	set.Float64("live-capital-limit", 0, "")
	set.String("token", "", "")
	set.String("risk-config", defaultRiskConfigPath, "")
	set.Bool("show-risk-config", false, "")
	previous := flag.CommandLine
	flag.CommandLine = set
	t.Cleanup(func() { flag.CommandLine = previous })
	return set, filepath.Join(t.TempDir(), "risk.json")
}

func startupRiskDurationDefault(t *testing.T, value ast.Expr) time.Duration {
	t.Helper()
	if literal, ok := value.(*ast.BasicLit); ok {
		n, err := strconv.ParseInt(literal.Value, 0, 64)
		if err != nil {
			t.Fatal(err)
		}
		return time.Duration(n)
	}
	product, ok := value.(*ast.BinaryExpr)
	if !ok || product.Op != token.MUL {
		t.Fatal("unsupported CLI duration default")
	}
	n := startupRiskDurationDefault(t, product.X)
	unit := product.Y.(*ast.SelectorExpr)
	if unit.X.(*ast.Ident).Name != "time" {
		t.Fatal("unexpected duration unit")
	}
	scale, ok := map[string]time.Duration{"Second": time.Second, "Minute": time.Minute, "Hour": time.Hour}[unit.Sel.Name]
	if !ok {
		t.Fatal("unsupported duration unit")
	}
	return n * scale
}

func startupRiskValues(set *flag.FlagSet) map[string]string {
	result := map[string]string{}
	for _, name := range startupRiskParameterNames {
		result[name] = set.Lookup(name).Value.String()
	}
	return result
}

func TestStartupRiskConfigExplicitDefaultsPreserveActualCLIDefaults(t *testing.T) {
	set, path := startupRiskFixture(t)
	before := startupRiskValues(set)
	// The root file is an owner's editable configuration, not an immutable
	// test fixture. Audit its initial migration separately; tests must also
	// remain valid after an intentional supported configuration edit.
	writeStartupPreset(t, path, before)
	if err := applyStartupRiskConfig(path, true, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, startupRiskValues(set)) {
		t.Fatal("moving risk to JSON changed current CLI defaults")
	}
}

func TestStartupRiskConfigEditableValuesAndOriginalCLIHavePriority(t *testing.T) {
	set, path := startupRiskFixture(t)
	if err := set.Parse([]string{"--risk-max-daily-loss=0.01"}); err != nil {
		t.Fatal(err)
	}
	owner := explicitStartupFlags(set)
	writeStartupPreset(t, path, map[string]string{"risk-max-daily-loss": ".02", "cooldown": "12m"})
	if err := applyStartupRiskConfig(path, true, owner); err != nil {
		t.Fatal(err)
	}
	if set.Lookup("risk-max-daily-loss").Value.String() != "0.01" || set.Lookup("cooldown").Value.String() != "12m0s" {
		t.Fatal("config edit or CLI override ignored")
	}
}

func TestStartupRiskConfigProfileOverridesFileButNotOriginalCLI(t *testing.T) {
	set, path := startupRiskFixture(t)
	if err := set.Parse([]string{"--risk-max-daily-loss=0.01"}); err != nil {
		t.Fatal(err)
	}
	owner := explicitStartupFlags(set)
	writeStartupPreset(t, path, map[string]string{"risk-max-daily-loss": ".02", "cooldown": "12m"})
	if err := applyStartupRiskConfig(path, true, owner); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(filepath.Dir(path), "profile.json")
	writeStartupPreset(t, profile, map[string]string{"risk-max-daily-loss": ".03", "cooldown": "15m"})
	if err := applyStartupProfile(profile, owner); err != nil {
		t.Fatal(err)
	}
	if set.Lookup("risk-max-daily-loss").Value.String() != "0.01" || set.Lookup("cooldown").Value.String() != "15m0s" {
		t.Fatal("file flag.Set was mistaken for the owner's CLI")
	}
}

func TestStartupRiskConfigMissingDefaultKeepsLegacyStartup(t *testing.T) {
	set, path := startupRiskFixture(t)
	before := startupRiskValues(set)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := applyStartupRiskConfig(defaultRiskConfigPath, false, nil); err != nil {
		t.Fatal(err)
	}
	if applyStartupRiskConfig(defaultRiskConfigPath, true, nil) == nil {
		t.Fatal("an explicitly selected missing config was ignored")
	}
	if err := applyStartupRiskConfig("", true, nil); err != nil || !reflect.DeepEqual(before, startupRiskValues(set)) {
		t.Fatal("empty or absent default changed legacy values", err)
	}
}

func TestStartupRiskConfigRejectsAuthorityAndUnknownFieldsAtomically(t *testing.T) {
	for _, name := range []string{"token", "live", "sandbox", "account", "risk-config", "show-risk-config", "strategy", "unknown"} {
		t.Run(name, func(t *testing.T) {
			set, path := startupRiskFixture(t)
			before := startupRiskValues(set)
			writeStartupPreset(t, path, map[string]string{"cooldown": "12m", name: "SYNTHETIC_SECRET"})
			err := applyStartupRiskConfig(path, true, map[string]bool{name: true})
			if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") || !reflect.DeepEqual(before, startupRiskValues(set)) {
				t.Fatal("untrusted file changed startup authority or disclosed a value", err)
			}
		})
	}
}

func TestStartupRiskConfigInvalidValuesCannotPartiallyApply(t *testing.T) {
	for name, value := range map[string]string{"risk-per-trade": "0", "risk-max-daily-loss": "NaN",
		"risk-max-pos-share": "2", "max-entry-attempts-day": "-1", "cooldown": "-1m",
		"risk-use-vol-stop": "perhaps", "max-order-share": "+Inf"} {
		t.Run(name, func(t *testing.T) {
			set, path := startupRiskFixture(t)
			before := startupRiskValues(set)
			writeStartupPreset(t, path, map[string]string{"after-loss-cooldown": "2h", name: value})
			if applyStartupRiskConfig(path, true, nil) == nil || !reflect.DeepEqual(before, startupRiskValues(set)) {
				t.Fatal("invalid risk file partially applied")
			}
		})
	}
}

func TestStartupRiskConfigRejectsMalformedOrLinkedFile(t *testing.T) {
	for name, raw := range map[string]string{"duplicate": `{"flags":{"cooldown":"12m","cooldown":"15m"}}`,
		"null": `{"flags":{"cooldown":null}}`, "alias": `{"flags":{},"Flags":{}}`,
		"number": `{"flags":{"risk-per-trade":0.008}}`, "trailing": `{"flags":{}} {}`} {
		t.Run(name, func(t *testing.T) {
			set, path := startupRiskFixture(t)
			before := startupRiskValues(set)
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if applyStartupRiskConfig(path, true, nil) == nil || !reflect.DeepEqual(before, startupRiskValues(set)) {
				t.Fatal("ambiguous risk configuration accepted")
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		_, path := startupRiskFixture(t)
		writeStartupPreset(t, path, map[string]string{"cooldown": "12m"})
		link := filepath.Join(filepath.Dir(path), "link.json")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if applyStartupRiskConfig(link, true, nil) == nil {
			t.Fatal("linked risk file accepted")
		}
	})
}

func TestStartupRiskConfigCannotSupplyLiveOwnerConsent(t *testing.T) {
	set, path := startupRiskFixture(t)
	if err := set.Parse([]string{"--live", "--live-confirm", "--live-capital-limit=1000"}); err != nil {
		t.Fatal(err)
	}
	owner := explicitStartupFlags(set)
	writeStartupPreset(t, path, map[string]string{"risk-max-drawdown": ".05", "max-entry-attempts-day": "50", "min-entry-interval": "1m"})
	if err := applyStartupRiskConfig(path, true, owner); err != nil {
		t.Fatal(err)
	}
	if !explicitStartupFlags(set)["risk-max-drawdown"] || owner["risk-max-drawdown"] || validateLiveFlagProvenance(true, owner) == nil {
		t.Fatal("configuration value was promoted into LIVE consent")
	}
}

func TestStartupRiskConfigDiagnosticContainsOnlyWhitelistedValues(t *testing.T) {
	set, _ := startupRiskFixture(t)
	if err := set.Set("token", "SYNTHETIC_SECRET_NEVER_EXPORT"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeStartupRiskConfiguration(&out, set); err != nil {
		t.Fatal(err)
	}
	var view struct {
		Parameters          map[string]string `json:"parameters"`
		BrokerConnected     bool              `json:"brokerConnected"`
		ExecutionAuthorized bool              `json:"executionAuthorized"`
		LiveApproved        bool              `json:"liveApproved"`
	}
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || !reflect.DeepEqual(view.Parameters, startupRiskValues(set)) ||
		strings.Contains(out.String(), "SYNTHETIC_SECRET") || view.BrokerConnected || view.ExecutionAuthorized || view.LiveApproved {
		t.Fatal("diagnostic leaked another flag or claimed authorization", err)
	}
}
