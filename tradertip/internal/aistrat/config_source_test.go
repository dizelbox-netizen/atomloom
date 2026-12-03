package aistrat

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sourceConfigFixture(t *testing.T, raw string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func assertConfigHasNoAuthority(t *testing.T, e ConfigEvidence) {
	t.Helper()
	if !e.ReadOnly || e.TrainingEligible || e.ExecutionAuthorized || e.ValidatedOOS || e.LiveApproved {
		t.Fatal("configuration gained model/trading authority", e)
	}
}
func TestAIConfigSourceExplicitMissingNeverPublishes(t *testing.T) {
	cfg, e, err := ReadConfigSource("")
	if err != nil || !reflect.DeepEqual(cfg, DefaultConfig()) || e.Status != "BUILTIN_DEFAULTS" || e.FilePresent != nil || !e.Available {
		t.Fatal(cfg, e, err)
	}
	assertConfigHasNoAuthority(t, e)
	p := filepath.Join(t.TempDir(), "never-created", "config.json")
	cfg, e, err = ReadConfigSource(p)
	if err == nil || !reflect.DeepEqual(cfg, Config{}) || e.Status != "MISSING" || e.FilePresent == nil || *e.FilePresent || e.Available {
		t.Fatal(cfg, e, err)
	}
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Fatal("read created parent")
	}
	assertConfigHasNoAuthority(t, e)
}
func TestAIConfigSourceStrictOverlayAndIdentity(t *testing.T) {
	raw := `{"schema":"ai-config-v1","model":{"decision_threshold":0.72},"shape":{"path_enabled":false},"storage":{"path":"synthetic-storage"},"data_dir":"ignored-selector"}`
	p := sourceConfigFixture(t, raw)
	cfg, e, err := ReadConfigSource(p)
	if err != nil || cfg.Model.DecisionThreshold != .72 || cfg.Model.Trees != DefaultConfig().Model.Trees || cfg.Shape.PathEnabled || cfg.BaseDir() != "synthetic-storage" || !e.LegacyDataDirIgnored || !e.RelativeStorageRoot || e.LegacyUnversioned {
		t.Fatal(cfg, e, err)
	}
	sum := sha256.Sum256([]byte(raw))
	if e.SourceSHA256 == nil || *e.SourceSHA256 != hex.EncodeToString(sum[:]) || e.SourceBytes == nil || *e.SourceBytes != len(raw) || e.FilePresent == nil || !*e.FilePresent {
		t.Fatal(e)
	}
	assertConfigHasNoAuthority(t, e)
	legacy, e, err := DecodeConfigSource([]byte(`{"model":{"decision_threshold":0.61}}`))
	if err != nil || !e.LegacyUnversioned || e.LegacyDataDirIgnored || legacy.Model.DecisionThreshold != .61 {
		t.Fatal(legacy, e, err)
	}
	if err := os.WriteFile(p, []byte(`{"model":{"decision_threshold":0.9}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if cfg.Model.DecisionThreshold != .72 {
		t.Fatal("file changed previous observation")
	}
}
func TestAIConfigSourceRejectsMalformedUnsafeAndUnsupported(t *testing.T) {
	cases := []string{``, `null`, `[]`, `{bad`, `{"schema":null}`, `{"schema":"future"}`, `{"model":{"algorithm":"unsupported"}}`,
		`{"model":{"class_weights":"none"}}`, `{"storage":{"format":"sqlite"}}`, `{"model":{"depth":65}}`,
		`{"shape":{"analog_weight":2}}`, `{"shape":{"path_val_frac":1}}`, `{"shape":{"path_horizons":[1,1]}}`,
		`{"shape":{"path_horizons":[-1]}}`, `{"shape":{"path_horizons":[999999]}}`, `{"min_gate":{"max_range_pos":2}}`,
		`{"strategy_names":["unknown"]}`, `{"strategy_names":["композит","композит"]}`, `{"labeling":{"lookahead_bars":0}}`,
		`{"model":{"decision_threshold":1e999}}`, `{"api_key":"SYNTHETIC_DO_NOT_PRINT"}`, `{"shape":{"amp_by_h":[1,2,3,4,5]}}`,
	}
	for i, raw := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			cfg, e, err := ReadConfigSource(sourceConfigFixture(t, raw))
			if err == nil || !reflect.DeepEqual(cfg, Config{}) || e.Available || e.Status != "REVIEW_REQUIRED" {
				t.Fatal("invalid settings became usable", i, e, err)
			}
			if strings.Contains(err.Error(), "SYNTHETIC_DO_NOT_PRINT") {
				t.Fatal("configuration error leaked input")
			}
			assertConfigHasNoAuthority(t, e)
		})
	}
	root := t.TempDir()
	real := sourceConfigFixture(t, `{}`)
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(root, "large.json")
	if err := os.WriteFile(large, bytes.Repeat([]byte{' '}, ConfigMaxBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{root, link, large} {
		cfg, e, err := ReadConfigSource(p)
		if err == nil || e.Available || cfg.BaseDir() != "" {
			t.Fatal(p, e, err)
		}
	}
}
func TestAIConfigDefaultsCreationIsExplicitAndExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := WriteDefaultConfigNew(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	cfg, e, err := ReadConfigSource(p)
	if err != nil || !reflect.DeepEqual(cfg, DefaultConfig()) || e.LegacyUnversioned || !e.Available {
		t.Fatal(cfg, e, err)
	}
	if err := WriteDefaultConfigNew(p); err == nil {
		t.Fatal("defaults overwrote an existing file")
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(raw, after) {
		t.Fatal("failed creation changed existing config")
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("default config not private", err)
	}
	parent := filepath.Join(t.TempDir(), "missing")
	if err := WriteDefaultConfigNew(filepath.Join(parent, "config.json")); err == nil {
		t.Fatal("implicit parent creation was permitted")
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatal("explicit creation created unexpected directories")
	}
	copy := e.Clone()
	*copy.SourceSHA256 = "changed"
	if *e.SourceSHA256 == "changed" {
		t.Fatal("evidence clone aliases source")
	}
}
