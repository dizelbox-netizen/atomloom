package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/proactive"
)

func TestProactiveSettingsStartupDisabledHasNoFilesystemSideEffects(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-created")
	if _, err := loadStartupProactiveSettings(dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("disabled preflight created storage")
	}
	if err := os.MkdirAll(filepath.Join(dir, "tune"), 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "tune/proactive.json")
	if err := os.WriteFile(p, []byte(`{"soft_size_mul":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadStartupProactiveSettings(dir, true); err == nil {
		t.Fatal("invalid existing config did not block startup")
	}
}

func TestProactiveSettingsAPIFileAndRuntimeAreSeparate(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "tune/proactive.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{tuneDataDir: root}
	request := func() proactiveStateResp {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
		var result proactiveStateResp
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return result
	}
	missing := request()
	if !missing.CfgAvailable || missing.CfgSource != "defaults" || missing.Cfg == nil || missing.CfgEvidence.FilePresent == nil || *missing.CfgEvidence.FilePresent {
		t.Fatal(missing)
	}
	if err := os.WriteFile(path, []byte(`{"soft_size_mul":0.25}`), 0600); err != nil {
		t.Fatal(err)
	}
	file := request()
	if !file.CfgAvailable || file.CfgSource != "file" || file.Cfg.SoftSizeMul != .25 || file.CfgEvidence.SourceSHA256 == nil {
		t.Fatal(file)
	}
	if err := os.WriteFile(path, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := request()
	if bad.CfgAvailable || bad.CfgSource != "unavailable" || bad.Cfg != nil || bad.CfgEvidence.Status != "REVIEW_REQUIRED" {
		t.Fatal("invalid became absent/default settings", bad)
	}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if !bytes.Equal(raw["cfg"], []byte("null")) {
		t.Fatal("unknown config became zero-valued parameters", w.Body.String())
	}
	cfg := proactive.DefaultCfg()
	cfg.SoftSizeMul = .6
	controller := proactive.NewIsolated(cfg)
	d.eng = &Engine{cfg: EngineConfig{Proactive: controller}}
	active := request()
	if !active.CfgAvailable || active.CfgSource != "runtime_controller" || active.Cfg.SoftSizeMul != .6 || active.CfgRuntimeSHA256 == nil || active.CfgEvidence.Status != "REVIEW_REQUIRED" {
		t.Fatal("bad disk settings replaced current controller", active)
	}
	if controller.Config().SoftSizeMul != .6 {
		t.Fatal("API mutated controller")
	}
}
