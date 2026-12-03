package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOptimizerStoreUIBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_OPT_STORAGE_NODE"), os.Getenv("TRADERTIP_OPT_STORAGE_DRIVER"), os.Getenv("TRADERTIP_OPT_STORAGE_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated optimizer browser driver required")
	}
	driverPath, pathErr := filepath.Abs(driver)
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	driver = driverPath
	root := optimizerStorageCWD(t)
	foreign := optimizerStorageFile(t, filepath.Join(root, "data"), "opt-live-report.json", `{"best":{"valid":true,"desc":"FOREIGN_NOT_SELECTED"}}`)
	d, tp := tuneTestDashboard(t)
	version := tp.SnapshotTable().Version
	optimizerStorageFile(t, d.tuneDataDir, "optimizer.json", `{"max_total_runs":17}`)
	good := optState{Phase: "готово", Verdict: "СИНТЕТИЧЕСКАЯ ДИАГНОСТИКА: проверка хранилища", Best: &optRes{Desc: "SELECTED_STORE_ONLY", Valid: true, N: 12, PF: 1.1}}
	if err := optSaveReport(good, d.tuneDataDir); err != nil {
		t.Fatal(err)
	}
	handler := d.handler()
	j := d.optJobP()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/corrupt" {
			if err := os.WriteFile(optReportPath(d.tuneDataDir), []byte("{"), 0600); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/restore" {
			if err := optSaveReport(good, d.tuneDataDir); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			j.mu.Lock()
			j.st = optState{}
			j.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/running" {
			j.mu.Lock()
			j.st = optState{Running: true, Phase: "СИНТЕТИЧЕСКОЕ НАБЛЮДЕНИЕ", Total: 2}
			j.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/advance" {
			j.mu.Lock()
			j.st.Done = 1
			j.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodGet && !(r.Method == http.MethodPost && r.URL.Path == "/api/tune/opt/apply") {
			http.Error(w, "fixture denies this method", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
	if len(files) != 1 {
		t.Fatal("unexpected proposal count", files)
	}
	proposalRaw, _ := os.ReadFile(files[0])
	var p struct {
		Payload        optState
		ReleaseAllowed bool
	}
	if json.Unmarshal(proposalRaw, &p) != nil || p.ReleaseAllowed || p.Payload.Best.Desc != "SELECTED_STORE_ONLY" || tp.SnapshotTable().Version != version {
		t.Fatal("proposal changed execution or imported foreign report")
	}
	other, _ := os.ReadFile(foreign)
	if string(other) != `{"best":{"valid":true,"desc":"FOREIGN_NOT_SELECTED"}}` {
		t.Fatal("foreign report changed")
	}
}
