package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func optimizerStorageCWD(t *testing.T) string {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
	return root
}
func optimizerStorageFile(t *testing.T, root, name, body string) string {
	t.Helper()
	path := filepath.Join(root, "tune", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func optimizerConfigRequest(t *testing.T, d *dashboard, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	d.apiTuneOptCfgHandler(w, httptest.NewRequest(method, "/api/tune/opt/cfg", strings.NewReader(body)))
	return w
}

func TestOptimizerStorageScopedConfigRead(t *testing.T) {
	root := optimizerStorageCWD(t)
	optimizerStorageFile(t, filepath.Join(root, "data"), "optimizer.json", `{"max_total_runs":101}`)
	isolate := filepath.Join(root, "isolated")
	optimizerStorageFile(t, isolate, "optimizer.json", `{"max_total_runs":17}`)
	w := optimizerConfigRequest(t, &dashboard{tuneDataDir: isolate}, http.MethodGet, "")
	var cfg optCfg
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &cfg) != nil || cfg.MaxRuns != 17 {
		t.Fatalf("wrong configuration scope: %d %s", w.Code, w.Body.String())
	}
}
func TestOptimizerStorageScopedConfigUpdate(t *testing.T) {
	root := optimizerStorageCWD(t)
	foreign := `{"max_total_runs":101}`
	foreignPath := optimizerStorageFile(t, filepath.Join(root, "data"), "optimizer.json", foreign)
	isolate := filepath.Join(root, "isolated")
	path := optimizerStorageFile(t, isolate, "optimizer.json", `{"max_total_runs":17}`)
	w := optimizerConfigRequest(t, &dashboard{tuneDataDir: isolate}, http.MethodPost, `{"engine":"ga"}`)
	var cfg optCfg
	raw, _ := os.ReadFile(path)
	other, _ := os.ReadFile(foreignPath)
	if w.Code != 200 || json.Unmarshal(raw, &cfg) != nil || cfg.Engine != "ga" || cfg.MaxRuns != 17 || string(other) != foreign {
		t.Fatalf("POST changed wrong store or lost settings: HTTP%d target=%s foreign=%s", w.Code, raw, other)
	}
}
func TestOptimizerStorageMalformedConfigVisible(t *testing.T) {
	root := optimizerStorageCWD(t)
	isolate := filepath.Join(root, "isolated")
	optimizerStorageFile(t, isolate, "optimizer.json", `{`)
	w := optimizerConfigRequest(t, &dashboard{tuneDataDir: isolate}, http.MethodGet, "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("damaged configuration presented as defaults: %d %s", w.Code, w.Body.String())
	}
}
func TestOptimizerStorageFailedWriteNotAcknowledged(t *testing.T) {
	root := optimizerStorageCWD(t)
	isolate := filepath.Join(root, "isolated")
	optimizerStorageFile(t, isolate, "optimizer.json", `{"max_total_runs":17}`)
	if err := os.Mkdir(filepath.Join(isolate, "tune", "optimizer.json.block"), 0700); err != nil {
		t.Fatal(err)
	}
	// A directory in place of the selected config cannot be read or replaced.
	if err := os.Rename(filepath.Join(isolate, "tune", "optimizer.json.block"), filepath.Join(isolate, "tune", "blocked.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(isolate, "tune", "optimizer.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(isolate, "tune", "blocked.json"), filepath.Join(isolate, "tune", "optimizer.json")); err != nil {
		t.Fatal(err)
	}
	w := optimizerConfigRequest(t, &dashboard{tuneDataDir: isolate}, http.MethodPost, `{"engine":"ga"}`)
	if w.Code < 400 {
		t.Fatalf("unwritable selected configuration acknowledged: %d %s", w.Code, w.Body.String())
	}
}
func TestOptimizerStorageScopedReportRead(t *testing.T) {
	root := optimizerStorageCWD(t)
	optimizerStorageFile(t, filepath.Join(root, "data"), "opt-live-report.json", `{"best":{"desc":"FOREIGN","valid":true}}`)
	isolate := filepath.Join(root, "isolated")
	optimizerStorageFile(t, isolate, "opt-live-report.json", `{"best":{"desc":"ISOLATED","valid":true}}`)
	w := httptest.NewRecorder()
	d := &dashboard{tuneDataDir: isolate}
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	var state optState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.Best == nil || state.Best.Desc != "ISOLATED" {
		t.Fatalf("report from wrong store: %d %s", w.Code, w.Body.String())
	}
}
func TestOptimizerStorageNoForeignReportFallback(t *testing.T) {
	root := optimizerStorageCWD(t)
	optimizerStorageFile(t, filepath.Join(root, "data"), "opt-live-report.json", `{"best":{"desc":"FOREIGN","valid":true}}`)
	w := httptest.NewRecorder()
	d := &dashboard{tuneDataDir: filepath.Join(root, "isolated")}
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	var state optState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.Best != nil {
		t.Fatalf("missing local report substituted with foreign best: %d %s", w.Code, w.Body.String())
	}
}
func TestOptimizerStorageMalformedReportVisible(t *testing.T) {
	root := optimizerStorageCWD(t)
	isolate := filepath.Join(root, "isolated")
	optimizerStorageFile(t, isolate, "opt-live-report.json", `{`)
	w := httptest.NewRecorder()
	d := &dashboard{tuneDataDir: isolate}
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("corrupt report hidden: %d %s", w.Code, w.Body.String())
	}
}
