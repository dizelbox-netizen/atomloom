package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeStartupPreset(t *testing.T, path string, values map[string]string) {
	t.Helper()
	raw, err := json.Marshal(profileSpec{Name: "synthetic", Flags: values})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStartupProfileOwnerBoundaryEvenWhenCLIShadowsPreset(t *testing.T) {
	set, path := startupProfileFixture(t)
	if err := set.Parse([]string{"--account=explicit-synthetic"}); err != nil {
		t.Fatal(err)
	}
	writeStartupPreset(t, path, map[string]string{"account": "preset-synthetic", "aaa-selection": "9"})
	if applyProfile(path) == nil || set.Lookup("account").Value.String() != "explicit-synthetic" || set.Lookup("aaa-selection").Value.String() != "1" {
		t.Fatal("unused profile authority was accepted or mutated startup values")
	}
}

func TestStartupProfileStrategyParametersAndManualOverrideRemainCompatible(t *testing.T) {
	set, path := startupProfileFixture(t)
	interval := set.Int("interval", 5, "")
	score := set.Float64("min-score", .5, "")
	cooldown := set.Duration("after-loss-cooldown", time.Minute, "")
	strategy := set.String("strategy", "old", "")
	if err := set.Parse([]string{"--interval=10"}); err != nil {
		t.Fatal(err)
	}
	writeStartupPreset(t, path, map[string]string{"interval": "ignored-invalid", "min-score": "0.75", "after-loss-cooldown": "3m", "strategy": "synthetic"})
	if err := applyProfile(path); err != nil {
		t.Fatal(err)
	}
	if *interval != 10 || *score != .75 || *cooldown != 3*time.Minute || *strategy != "synthetic" {
		t.Fatal("valid parameter preset or manual priority broken")
	}
}

func TestStartupProfileInvalidNumericValuesNeverPartiallyApply(t *testing.T) {
	for _, value := range []string{"bad", "NaN", "+Inf", "1e999"} {
		t.Run(value, func(t *testing.T) {
			set, path := startupProfileFixture(t)
			number := set.Float64("zzz-number", .5, "")
			writeStartupPreset(t, path, map[string]string{"aaa-selection": "9", "zzz-number": value})
			if applyProfile(path) == nil || *number != .5 || set.Lookup("aaa-selection").Value.String() != "1" {
				t.Fatal("invalid preset partially applied")
			}
		})
	}
}

func TestStartupProfileParsesAllStandardScalarFlagTypes(t *testing.T) {
	set, path := startupProfileFixture(t)
	boolean := set.Bool("switch", false, "")
	integer := set.Int("integer", 0, "")
	long := set.Int64("long", 0, "")
	unsigned := set.Uint("unsigned", 0, "")
	unsignedLong := set.Uint64("unsigned-long", 0, "")
	writeStartupPreset(t, path, map[string]string{"switch": "true", "integer": "0x10", "long": "-20", "unsigned": "4", "unsigned-long": "5"})
	if err := applyProfile(path); err != nil {
		t.Fatal(err)
	}
	if !*boolean || *integer != 16 || *long != -20 || *unsigned != 4 || *unsignedLong != 5 {
		t.Fatal("standard scalar preset changed meanings")
	}
}

type startupCustomValue struct{ sets int }

func (*startupCustomValue) String() string     { return "1" }
func (*startupCustomValue) Get() any           { return 1 }
func (v *startupCustomValue) Set(string) error { v.sets++; return nil }

func TestStartupProfileNeverInvokesUnvalidatedCustomSetter(t *testing.T) {
	set, path := startupProfileFixture(t)
	value := &startupCustomValue{}
	set.Var(value, "zzz-custom", "")
	writeStartupPreset(t, path, map[string]string{"aaa-selection": "9", "zzz-custom": "9"})
	if applyProfile(path) == nil || value.sets != 0 || set.Lookup("aaa-selection").Value.String() != "1" {
		t.Fatal("custom setter side effect or partial application")
	}
}

func TestStartupProfileOversizeAndSymlinkAreRejected(t *testing.T) {
	_, path := startupProfileFixture(t)
	if err := os.WriteFile(path, []byte(strings.Repeat(" ", (1<<20)+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if applyProfile(path) == nil {
		t.Fatal("oversized preset accepted")
	}
	other := filepath.Join(filepath.Dir(path), "other.json")
	writeStartupPreset(t, other, map[string]string{"aaa-selection": "9"})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if applyProfile(path) == nil {
		t.Fatal("symlink preset accepted")
	}
}

func TestStartupProfileLiveLimitsRequireOriginalOwnerCLI(t *testing.T) {
	for _, missing := range []string{"live", "live-confirm", "live-capital-limit", "risk-max-daily-loss", "risk-max-drawdown", "risk-max-pos-share", "risk-per-trade", "max-entries-day", "max-entry-attempts-day", "min-entry-interval"} {
		t.Run(missing, func(t *testing.T) {
			supplied := map[string]bool{}
			for _, name := range []string{"live", "live-confirm", "live-capital-limit", "risk-max-daily-loss", "risk-max-drawdown", "risk-max-pos-share", "risk-per-trade", "max-entries-day", "max-entry-attempts-day", "min-entry-interval"} {
				supplied[name] = name != missing
			}
			if err := validateLiveFlagProvenance(true, supplied); err == nil || !strings.Contains(err.Error(), "--"+missing) {
				t.Fatal("missing owner choice became consent", missing, err)
			}
			supplied[missing] = true
			if err := validateLiveFlagProvenance(true, supplied); err != nil {
				t.Fatal("complete synthetic provenance refused", err)
			}
		})
	}
	if err := validateLiveFlagProvenance(false, nil); err != nil {
		t.Fatal("sandbox/backtest gained LIVE requirements", err)
	}
}

func TestStartupProfileVisitedAfterPresetCannotForgeOwnerProvenance(t *testing.T) {
	set, path := startupProfileFixture(t)
	set.Float64("risk-max-drawdown", 0, "")
	if err := set.Parse([]string{"--sandbox"}); err != nil {
		t.Fatal(err)
	}
	owner := explicitStartupFlags(set)
	writeStartupPreset(t, path, map[string]string{"risk-max-drawdown": "0.1"})
	if err := applyProfile(path); err != nil {
		t.Fatal(err)
	}
	if !explicitStartupFlags(set)["risk-max-drawdown"] || owner["risk-max-drawdown"] {
		t.Fatal("fixture did not preserve distinct CLI/preset origins")
	}
	if validateLiveFlagProvenance(true, owner) == nil {
		t.Fatal("profile's flag.Set turned into LIVE permission")
	}
}
