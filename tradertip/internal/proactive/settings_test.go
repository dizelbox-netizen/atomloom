package proactive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func settingsFixture(t *testing.T, raw string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func noSettingsAuthority(t *testing.T, s Settings) {
	t.Helper()
	v := s.Evidence
	if !v.ReadOnly || v.TrainingEligible || v.ExecutionAuthorized || v.ValidatedOOS || v.LiveApproved {
		t.Fatal("settings acquired trade/research authority", v)
	}
}
func TestProactiveSettingsStrictPartialOverlayAndSingleSource(t *testing.T) {
	raw := `{"soft_size_mul":0.25,"schema":"branch-rules-v1","rules":[{"name":"S2_scale_out","state":"S2","action":"exit_partial","scale_pct":0.5,"enabled":false}],"rulesBuiltAt":"2026-11-12T10:00","note":"explicit fixture"}`
	p := settingsFixture(t, raw)
	s, err := LoadSettings(p, true)
	if err != nil || s.Config.SoftSizeMul != .25 || s.Config.StopATR != DefaultCfg().StopATR || !reflect.DeepEqual(s.Config.Forbidden, DefaultCfg().Forbidden) || s.Rules == nil || !s.Rules.Enabled("S2_scale_out") || s.Rules.Note != "explicit fixture" {
		t.Fatal(s, err)
	}
	noSettingsAuthority(t, s)
	h := sha256.Sum256([]byte(raw))
	if *s.Evidence.SourceSHA256 != hex.EncodeToString(h[:]) || *s.Evidence.SourceBytes != len(raw) || !*s.Evidence.FilePresent || s.Evidence.LegacyUnversionedRules {
		t.Fatal(s.Evidence)
	}
	if err := os.WriteFile(p, []byte(`{"soft_size_mul":0.9}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s.Config.SoftSizeMul != .25 || s.Rules.ScalePct("S2_scale_out") != .5 {
		t.Fatal("loaded startup state changed with disk")
	}
	legacy, err := DecodeSettings([]byte(`{"rules":[{"name":"fixture","action":"hold"}]}`), false)
	if err != nil || !legacy.Evidence.LegacyUnversionedRules || legacy.Rules.Enabled("fixture") {
		t.Fatal(legacy, err)
	}
	noSettingsAuthority(t, legacy)
	for _, raw := range []string{`{}`, `{"forbidden":[]}`, `{"forbidden":[{"from":0,"to":20,"reason":"fixture"}]}`} {
		if _, err := DecodeSettings([]byte(raw), false); err != nil {
			t.Fatal("documented overlay rejected", raw, err)
		}
	}
}

func TestProactiveSessionConfigKeepsExplicitWindows(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      []ForbiddenWin
	}{
		{"inherited", `{"soft_size_mul":0.25}`, []ForbiddenWin{
			{From: 0, To: 15, Reason: "первый установочный всплеск"},
			{From: 500, To: 530, Reason: "предзакрытие"},
		}},
		{"explicit", `{"soft_size_mul":0.25,"forbidden":[{"From":235,"To":250,"Reason":"явное окно"}]}`, []ForbiddenWin{
			{From: 235, To: 250, Reason: "явное окно"},
		}},
		{"explicit empty", `{"soft_size_mul":0.25,"forbidden":[]}`, []ForbiddenWin{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := DecodeSettings([]byte(tc.raw), true)
			if err != nil {
				t.Fatal(err)
			}
			cfg := s.SessionConfig(true)
			if cfg.SoftSizeMul != .25 || !reflect.DeepEqual(cfg.Forbidden, tc.want) {
				t.Fatalf("reviewed schedule config has windows %+v, want %+v", cfg.Forbidden, tc.want)
			}
			if !reflect.DeepEqual(s.SessionConfig(false), s.Config) {
				t.Fatal("legacy configuration changed")
			}
		})
	}
}

func TestProactiveSettingsUnknownAndDamagedNeverBecomeMissing(t *testing.T) {
	cases := []string{`null`, `[]`, `false`, `{oops`, `{"schema":"draft-v1"}`, `{"enabled":null}`, `{"rules":null}`, `{"note":null}`, `{"forbidden":null}`, `{"rules":{}}`,
		`{"rules":[{"name":"x","action":"exit","action":"hold"}]}`, `{"rules":[{"name":"x","action":"exit","Action":"hold"}]}`,
		`{"rules":[{"name":"x","action":"exit","extra":1}]}`, `{"rules":[{"name":"x","action":"exit","scale_pct":null}]}`,
		`{"rules":[{"name":"x","action":"exit_partial","scale_pct":1}]}`, `{"rules":[{"name":"x","action":"unknown"}]}`,
		`{"rules":[{"name":"x","action":"exit"},{"name":"x","action":"hold"}]}`, `{"rules":[{"name":"x","action":"exit","horizon_min":-1}]}`,
		`{"forbidden":[{"From":0,"To":20,"from":1}]}`, `{"forbidden":[{"To":20}]}`, `{"forbidden":[{"From":0,"To":0}]}`,
		`{"forbidden":[{"From":0,"To":20,"other":1}]}`, `{"forbidden":[{"From":null,"To":20}]}`,
		`{"max_trades_per_day":-1}`, `{"soft_size_mul":1.01}`, `{"stop_atr":-1}`, `{"mc_sim":20001}`, `{"mc_max_pstop":2}`, `{"vol_mult":1e999}`, `{"branch_cap":99999999}`,
		`{"Enabled":true}`, `{"max_trades_per_day":2,"max_trades_per_day":100}`, `{"liveApproved":true}`,
	}
	for i, raw := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			p := settingsFixture(t, raw)
			s, err := LoadSettings(p, true)
			if err == nil || s.Evidence.Status != "REVIEW_REQUIRED" || s.Evidence.Available || s.Evidence.FilePresent == nil || !*s.Evidence.FilePresent || s.Rules != nil || s.Config.Enabled {
				t.Fatal("bad file became usable or missing", raw, s, err)
			}
			noSettingsAuthority(t, s)
			if _, err := LoadRules(p, true); err == nil {
				t.Fatal("rules loader bypassed common decoder", raw)
			}
		})
	}
	missing := filepath.Join(t.TempDir(), "absent", "settings.json")
	s, err := LoadSettings(missing, true)
	if err != nil || !s.Evidence.Available || s.Evidence.Status != "BUILTIN_DEFAULTS" || s.Evidence.FilePresent == nil || *s.Evidence.FilePresent || !reflect.DeepEqual(s.Config, DefaultCfg()) {
		t.Fatal(s, err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !os.IsNotExist(err) {
		t.Fatal("read-only loader created directories")
	}
}
func TestProactiveSettingsBoundedAndSafeFileSource(t *testing.T) {
	root := t.TempDir()
	oversize := filepath.Join(root, "large.json")
	if err := os.WriteFile(oversize, bytes.Repeat([]byte{' '}, SettingsMaxBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	actual := settingsFixture(t, `{}`)
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(actual, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{oversize, root, link} {
		s, err := LoadSettings(p, true)
		if err == nil || s.Evidence.Available || s.Config.Enabled {
			t.Fatal(p, s, err)
		}
	}
}
func TestProactiveDraftArchiveNeverActivatesAndRetainsFailures(t *testing.T) {
	dir := t.TempDir()
	rep := draftFixtureReport()
	r, err := SaveRulesDraftArtifact(dir, rep)
	if err != nil || r.Status != "RESEARCH_ONLY" || r.ExecutionAuthorized || r.ValidatedOOS || r.LiveApproved || r.Rules != 1 {
		t.Fatal(r, err)
	}
	p := filepath.Join(dir, "tune/proactive-drafts", r.ID+".json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if r.ID != hex.EncodeToString(sum[:]) {
		t.Fatal("draft ID does not identify exact bytes")
	}
	for _, loader := range []func(string, bool) (Settings, error){LoadSettings} {
		s, err := loader(p, true)
		if err == nil || s.Evidence.Available {
			t.Fatal("draft became executable", s, err)
		}
	}
	if _, err := LoadRules(p, true); err == nil {
		t.Fatal("draft consumed as active rules")
	}
	again, err := SaveRulesDraftArtifact(dir, rep)
	if err != nil || again.ID != r.ID {
		t.Fatal("same report not idempotent", again, err)
	}
	rep.Rules[0].Verdict = "ОТКЛОНЕНО synthetic fixture"
	failed, err := SaveRulesDraftArtifact(dir, rep)
	if err != nil || failed.ID == r.ID || failed.Rules != 0 {
		t.Fatal("rejected study lost", failed, err)
	}
	newRaw, err := os.ReadFile(filepath.Join(dir, "tune/proactive-drafts", failed.ID+".json"))
	if err != nil || !strings.Contains(string(newRaw), "ОТКЛОНЕНО") {
		t.Fatal("failed report missing", err)
	}
	retained, _ := os.ReadFile(p)
	if !bytes.Equal(raw, retained) {
		t.Fatal("new study overwrote prior artifact")
	}
	if err := os.WriteFile(p, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	rep.Rules[0].Verdict = draftFixtureReport().Rules[0].Verdict
	if _, err := SaveRulesDraftArtifact(dir, rep); err == nil {
		t.Fatal("corrupt existing artifact was silently overwritten")
	}
}
func TestProactiveDraftErrorsAreReportedWithoutTouchingActiveFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := SaveRulesDraftArtifact(dir, nil); err == nil {
		t.Fatal("nil report accepted")
	}
	rep := draftFixtureReport()
	rep.Rules[0].EdgeRub = math.NaN()
	if _, err := SaveRulesDraftArtifact(dir, rep); err == nil {
		t.Fatal("unencodable report silently ignored")
	}
	if err := os.WriteFile(filepath.Join(dir, "tune"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveRulesDraftArtifact(dir, draftFixtureReport()); err == nil {
		t.Fatal("directory failure silently ignored")
	}
}
