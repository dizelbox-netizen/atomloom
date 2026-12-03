package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/researchactivity"
)

func researchVolumeActivityWebFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "research/volume-fixture")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	definition := []byte(`{"history":{"columns":["name","title","type","precision"],"data":[["VOLUME","Объем сделок за день, штук ценных бумаг","number",0]]}}`)
	reg, _ := json.Marshal(map[string]any{"schema": "bounded-candle-vs-daily-volume-consistency-v1", "id": "web-volume-fixture", "cases": []any{map[string]any{"ticker": "A", "day": "2019-11-05"}}, "dailyDefinitionSHA256": researchactivity.Hash(definition), "financialExperimentBudget": 0, "brokerRequestBudget": 0})
	code, _ := json.Marshal(map[string]string{"internal/marketmeta/volume_source.go": strings.Repeat("a", 64), "research/volume-fixture/registration.json": researchactivity.Hash(reg)})
	zero, no, yes := 0, false, true
	result := researchactivity.VolumeDiagnostic{Schema: researchactivity.VolumeDiagnosticSchema, ResearchID: "web-volume-fixture", ProducerCodeID: researchactivity.Hash(code), RegistrationSHA256: researchactivity.Hash(reg), RegistrationPath: "research/volume-fixture/registration.json", Decision: "NO_TRADE", NewFinancialRuns: &zero, BrokerCalls: &zero, TraderRestarts: &zero, PreviouslyViewedData: &yes, TrainingEligible: &no, ExecutionAuthorized: &no, ValidatedOOS: &no, LiveApproved: &no,
		Inputs: []marketmeta.VolumeSourceInput{{Ticker: "A", Day: "2019-11-05", Definition: definition, Daily: []byte(`{"history":{"columns":["SECID","BOARDID","TRADEDATE","VOLUME","TRADINGSESSION"],"data":[["A","TQBR","2019-11-05",600,3]]}}`), Pages: [][]byte{[]byte(`{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 10:00:00",600]]}}`), []byte(`{"candles":{"columns":["begin","volume"],"data":[]}}`)}}}}
	resultRaw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	in := researchactivity.Input{Schema: researchactivity.Schema, Kind: "DIAGNOSTIC", Title: "Сверка объёма, синтетический источник", Sources: map[string]researchactivity.Ref{}}
	inventory := map[string]string{}
	for role, raw := range map[string][]byte{"result": resultRaw, "registration": reg, "code": code} {
		name := role + ".json"
		if err := os.WriteFile(filepath.Join(directory, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		identity := researchactivity.Hash(raw)
		in.Sources[role] = researchactivity.Ref{Path: "research/volume-fixture/" + name, SHA256: identity}
		inventory[name] = identity
	}
	evidence, _ := json.Marshal(inventory)
	if err := os.WriteFile(filepath.Join(directory, "evidence.json"), evidence, 0600); err != nil {
		t.Fatal(err)
	}
	in.Sources["evidence"] = researchactivity.Ref{Path: "research/volume-fixture/evidence.json", SHA256: researchactivity.Hash(evidence)}
	if _, err := researchactivity.Publish(root, in, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestResearchVolumeEvidenceUsesExistingReadOnlyAPIWithoutBrokerOrRiskMutation(t *testing.T) {
	root := researchVolumeActivityWebFixture(t)
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := researchConsoleDashboard(root)
	d.eng, d.br = e, br
	w := httptest.NewRecorder()
	researchConsoleHandler(d).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/activity?kind=DIAGNOSTIC", nil))
	var response struct {
		researchactivity.View
		Archive activityArchiveJoin `json:"archive"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Items) != 1 || response.Items[0].Facts.VolumeStudy == nil {
		t.Fatal("volume evidence absent from existing API", w.Code, w.Body.String())
	}
	s := response.Items[0].Facts.VolumeStudy
	if s.Decision != "NO_TRADE" || s.Matched != 1 || s.TrainingEligible || s.ExecutionAuthorized || response.ExecutionAuthorized || response.ValidatedOOS || response.LiveApproved || response.Archive.ObservedActivityRuns != 0 || response.Archive.Added != 0 || br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("volume study promoted permission or portfolio counters", response)
	}
	for name, value := range inspectionFiles(t, e.statePath) {
		if before[name] != value {
			t.Fatal("evidence changed financial state", name)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		w = httptest.NewRecorder()
		researchConsoleHandler(d).ServeHTTP(w, httptest.NewRequest(method, "/api/research/activity", nil))
		if w.Code != 405 {
			t.Fatal("mutation accepted", method, w.Code)
		}
	}
}

func TestResearchVolumeEvidenceAssetsAvailableWithoutLegacySnapshot(t *testing.T) {
	d := researchConsoleDashboard(researchVolumeActivityWebFixture(t))
	handler := researchConsoleHandler(d)
	for _, path := range []string{"/research", "/assets/research_volume.js", "/assets/research_activity.js"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal("missing integrated page/asset", path, w.Code)
		}
		if path == "/research" && !strings.Contains(w.Body.String(), `/assets/research_volume.js`) {
			t.Fatal("volume renderer not loaded")
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/research", nil))
	if w.Code != 503 {
		t.Fatal("fixture unexpectedly contains a legacy snapshot")
	}
}

func TestVolumeEvidenceActualReadOnlyBrowser(t *testing.T) {
	root, script, node, out := os.Getenv("RDI1_BROWSER_ROOT"), os.Getenv("RDI1_BROWSER_SCRIPT"), os.Getenv("RDI1_BROWSER_NODE"), os.Getenv("RDI1_BROWSER_OUTPUT")
	if root == "" || script == "" || node == "" || out == "" {
		t.Skip("explicit detached volume-only evidence/browser inputs required")
	}
	d := researchConsoleDashboard(root)
	e, br := inspectionEngine(t)
	d.eng, d.br = e, br
	before := inspectionFiles(t, e.statePath)
	server := httptest.NewServer(researchConsoleHandler(d))
	defer server.Close()
	cmd := exec.Command(node, script, server.URL, out)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal("read-only volume browser failed", err)
	}
	if br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("research browser touched broker")
	}
	for name, value := range inspectionFiles(t, e.statePath) {
		if before[name] != value {
			t.Fatal("browser changed financial state", name)
		}
	}
}
