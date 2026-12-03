package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResearchDrawdownActualBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_DRAWDOWN_NODE"), os.Getenv("TRADERTIP_DRAWDOWN_DRIVER"), os.Getenv("TRADERTIP_DRAWDOWN_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated drawdown browser required")
	}
	absolute, err := filepath.Abs(driver)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchRoot: t.TempDir(), researchReportPath: writeResearchDrawdown(t, researchDrawdownFixture(t))}
	handler := researchConsoleHandler(d)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read only", 405)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/research" {
			http.Error(w, "isolated source unavailable", 503)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, absolute, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal("drawdown browser", err)
	}
}
