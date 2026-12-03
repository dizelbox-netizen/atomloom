package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"tradertip/internal/executionprofile"
)

func TestProfileCheckIntegrityRefusesNullComponentsWithoutOutput(t *testing.T) {
	for _, name := range []string{"adaptive", "tuning", "ai", "ai2", "forecastBuffer", "experienceModel"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := profileConfigurationFixture(t, dir)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			doc["configuredComponents"].(map[string]any)[name] = nil
			raw, err = json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			var out, errs bytes.Buffer
			if err := run([]string{"--compose", "--configuration", path}, &out, &errs); err == nil || out.Len() != 0 {
				t.Fatal("CLI emitted a candidate from an unknown component state")
			}
		})
	}
}

func TestProfileCheckIntegrityInspectsUnavailableAdaptiveReason(t *testing.T) {
	dir := t.TempDir()
	configuration := profileConfigurationFixture(t, dir)
	raw, err := os.ReadFile(configuration)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"adaptive":false`), []byte(`"adaptive":true`), 1)
	profile, err := executionprofile.Build(executionprofile.Input{Artifacts: map[string][]byte{
		"configuration": raw,
	}, Issues: map[string]string{"adaptive": "snapshot_busy"}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "profile.json")
	if err := os.WriteFile(path, profile.Artifact(), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := run([]string{"--profile", path, "--expected-profile-sha256", profile.Info().ID}, &out, &errs); err != nil {
		t.Fatal("CLI cannot inspect a genuine negative capture", err)
	}
	var result executionprofile.Info
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || !reflect.DeepEqual(profile.Info(), result) || result.ExecutionAuthorized || result.FullProfileReady {
		t.Fatal("CLI changed captured failure metadata", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, profile.Artifact()) {
		t.Fatal("inspection modified profile bytes")
	}
}
