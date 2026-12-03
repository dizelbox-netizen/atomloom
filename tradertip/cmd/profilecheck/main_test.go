package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/executionprofile"
)

func profileConfigurationFixture(t *testing.T, dir string) string {
	t.Helper()
	raw := []byte(`{"schema":"execution-configuration-v1","configuredComponents":{"adaptive":false,"tuning":false,"ai":false,"ai2":false,"forecastBuffer":false,"experienceModel":false},"safetyLatches":{"experienceRequired":false,"tuningRequired":false},"behaviorPassports":null,"activeProactiveConfig":null}`)
	path := filepath.Join(dir, "configuration.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProfileCheckComposeAndInspectAreReadOnly(t *testing.T) {
	dir := t.TempDir()
	configuration := profileConfigurationFixture(t, dir)
	var out, errs bytes.Buffer
	if err := run([]string{"--compose", "--configuration", configuration}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	profile, err := executionprofile.Parse(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "profile.json")
	if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--profile", path, "--expected-profile-sha256", profile.Info().ID}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["status"] != "VERIFIED_CAPTURED_COMPONENTS" || result["readOnly"] != true || result["executionAuthorized"] != false || result["fullProfileReady"] != false || result["liveAuthorized"] != false {
		t.Fatal("inspection overstated authority", out.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal("tool modified input directory")
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, profile.Artifact()) {
		t.Fatal("tool changed exact input")
	}
}

func TestProfileCheckRejectsUnpinnedChangedAndMixedInputs(t *testing.T) {
	dir := t.TempDir()
	configuration := profileConfigurationFixture(t, dir)
	var out, errs bytes.Buffer
	if err := run([]string{"--compose", "--configuration", configuration}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	profile, _ := executionprofile.Parse(out.Bytes())
	path := filepath.Join(dir, "profile.json")
	os.WriteFile(path, out.Bytes(), 0600)
	for _, args := range [][]string{
		{}, {"--profile", path},
		{"--profile", path, "--expected-profile-sha256", strings.Repeat("0", 64)},
		{"--compose", "--configuration", configuration, "--profile", path},
		{"--profile", path, "--expected-profile-sha256", profile.Info().ID, "--configuration", configuration},
	} {
		out.Reset()
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("ambiguous or unpinned input accepted")
		}
	}
	os.WriteFile(path, append(profile.Artifact(), '\n'), 0600)
	out.Reset()
	if err := run([]string{"--profile", path, "--expected-profile-sha256", profile.Info().ID}, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("modified bytes accepted")
	}
}

func TestProfileCheckRejectsSymbolicConfiguration(t *testing.T) {
	dir := t.TempDir()
	configuration := profileConfigurationFixture(t, dir)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(configuration, link); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := run([]string{"--compose", "--configuration", link}, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("symbolic input accepted")
	}
}

func TestProfileCheckAdaptiveArtifactRoundTripAndMixedInputRejection(t *testing.T) {
	dir := t.TempDir()
	cfg := profileConfigurationFixture(t, dir)
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"adaptive":false`), []byte(`"adaptive":true`), 1)
	if err := os.WriteFile(cfg, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := adaptation.Capture(adaptation.Config{Streak: 1, Scale: .5, MinTrades: 1}, adaptation.State{DatasetSHA256: strings.Repeat("b", 64), Tickers: map[string]adaptation.Statistic{}, TickerResets: map[string]time.Time{}})
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "adaptive.json")
	if err := os.WriteFile(state, a.Artifact(), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := run([]string{"--compose", "--configuration", cfg, "--adaptive-state", state}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	s, err := executionprofile.Parse(out.Bytes())
	if err != nil || s.Info().Components[3].ID != a.Info().ID {
		t.Fatal("adaptive CLI identity lost", err)
	}
	profile := filepath.Join(dir, "profile.json")
	if err := os.WriteFile(profile, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--profile", profile, "--expected-profile-sha256", s.Info().ID, "--adaptive-state", state}, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("inspection accepted composition inputs")
	}
}
