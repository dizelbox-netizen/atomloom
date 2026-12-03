package aistrat

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAIConfigRegressionReadDoesNotPublishDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new", "config.json")
	_, _ = Load(p)
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Fatal("configuration read created storage or published defaults", err)
	}
}

func TestAIConfigRegressionRejectsAmbiguousAndInvalidSettings(t *testing.T) {
	for name, raw := range map[string]string{
		"duplicate":    `{"analysis_interval_min":5,"analysis_interval_min":1}`,
		"nested-alias": `{"model":{"decision_threshold":0.5,"DECISION_THRESHOLD":0.1}}`,
		"unknown":      `{"model":{"decision_threshlod":0.9}}`,
		"null":         `{"model":null}`, "nested-null": `{"model":{"decision_threshold":null}}`,
		"interval": `{"analysis_interval_min":7}`, "probability": `{"model":{"decision_threshold":2}}`,
		"storage": `{"storage":{"path":""}}`, "root-null": `null`,
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(p); err == nil {
				t.Fatal("invalid/ambiguous AI configuration accepted", name)
			}
		})
	}
}

func TestAIConfigRegressionFailureCannotReturnUsablePartialConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"storage":{"path":"synthetic-changed-root"},"model":{"trees":"invalid"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err == nil || !reflect.DeepEqual(cfg, Config{}) {
		t.Fatal("failed decode returned a usable partial configuration", cfg.BaseDir(), err)
	}
}
