package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests also compile unchanged against the pre-fix frozen source.
// They only operate on a private FlagSet, never main or a broker.
func startupProfileFixture(t *testing.T) (*flag.FlagSet, string) {
	t.Helper()
	previous := flag.CommandLine
	set := flag.NewFlagSet("isolated-startup-profile", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.Int("aaa-selection", 1, "synthetic parameter")
	set.Bool("live", false, "")
	set.Bool("live-confirm", false, "")
	set.Bool("sandbox", true, "")
	set.Bool("trade", false, "")
	set.Float64("live-capital-limit", 0, "")
	for _, name := range []string{"broker", "account", "token", "token-file", "data", "journal", "portfolio", "profile"} {
		set.String(name, "", "")
	}
	flag.CommandLine = set
	t.Cleanup(func() { flag.CommandLine = previous })
	return set, filepath.Join(t.TempDir(), "preset.json")
}

func TestStartupProfileRegressionCannotSupplyOwnerAuthority(t *testing.T) {
	for name, value := range map[string]string{
		"live": "true", "live-confirm": "true", "sandbox": "false", "trade": "true",
		"live-capital-limit": "1000", "broker": "tinkoff", "account": "SYNTHETIC_ACCOUNT",
		"token": "SYNTHETIC_DO_NOT_PRINT", "token-file": "SYNTHETIC_PATH",
		"data": "SYNTHETIC_PATH", "journal": "SYNTHETIC_PATH", "portfolio": "SYNTHETIC_PATH", "profile": "SYNTHETIC_PATH",
	} {
		t.Run(name, func(t *testing.T) {
			set, path := startupProfileFixture(t)
			before := set.Lookup(name).Value.String()
			raw, _ := json.Marshal(profileSpec{Name: "synthetic", Flags: map[string]string{"aaa-selection": "9", name: value}})
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			err := applyProfile(path)
			if err == nil {
				t.Fatal("preset accepted an owner-only flag", name)
			}
			if set.Lookup(name).Value.String() != before || set.Lookup("aaa-selection").Value.String() != "1" {
				t.Fatal("rejected preset mutated its private FlagSet")
			}
			if strings.Contains(err.Error(), "SYNTHETIC_DO_NOT_PRINT") {
				t.Fatal("profile failure disclosed a credential value")
			}
		})
	}
}

func TestStartupProfileRegressionRejectsAmbiguousOrPartialPreset(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown-flag":       `{"flags":{"aaa-selection":"9","zzz-unknown":"1"}}`,
		"invalid-late-value": `{"flags":{"aaa-selection":"9","live-capital-limit":"bad-number"}}`,
		"duplicate-root":     `{"flags":{"aaa-selection":"9"},"flags":{"aaa-selection":"3"}}`,
		"duplicate-flag":     `{"flags":{"aaa-selection":"9","aaa-selection":"3"}}`,
		"unknown-field":      `{"flags":{"aaa-selection":"9"},"executionAuthorized":true}`,
		"null-value":         `{"flags":{"aaa-selection":null}}`,
		"null-flags":         `{"flags":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			set, path := startupProfileFixture(t)
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if err := applyProfile(path); err == nil {
				t.Fatal("ambiguous or invalid preset accepted")
			}
			if set.Lookup("aaa-selection").Value.String() != "1" {
				t.Fatal("failed preset partially applied earlier values")
			}
		})
	}
}

func TestStartupProfileRegressionRejectsRootAliases(t *testing.T) {
	for name, raw := range map[string]string{
		"flags-alias":    `{"flags":{"aaa-selection":"9"},"Flags":{"aaa-selection":"3"}}`,
		"metadata-alias": `{"name":"first","Name":"second","flags":{"aaa-selection":"9"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			set, path := startupProfileFixture(t)
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if applyProfile(path) == nil || set.Lookup("aaa-selection").Value.String() != "1" {
				t.Fatal("case alias changed the canonical preset fields")
			}
		})
	}
}
