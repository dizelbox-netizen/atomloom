package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func dailyV9ConsoleFixture(t *testing.T) string {
	t.Helper()
	root := os.Getenv("DCI1_CONSOLE_FIXTURE")
	if root != "" {
		return root
	}
	root = filepath.FromSlash("research/current-research-release-2026-11-17/testdata/v9-console")
	raw, err := os.ReadFile(filepath.Join(root, "FILES.json"))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != "d3126585a553ad96eb67f28693f2a88793976a61e722a1f87c0e191b94303c7f" {
		t.Fatal("saved v9 console fixture manifest missing or changed", err)
	}
	var files map[string]string
	if err := json.Unmarshal(raw, &files); err != nil || len(files) != 37 {
		t.Fatal("saved v9 console fixture inventory differs", err)
	}
	for name, digest := range files {
		if !filepath.IsLocal(name) {
			t.Fatal("fixture path must stay relative", name)
		}
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
			t.Fatal("saved v9 console fixture missing or changed", name, err)
		}
	}
	return root
}

func TestResearchDailyV9ActualQuality(t *testing.T) {
	root := dailyV9ConsoleFixture(t)
	handler := researchConsoleHandler(researchConsoleDashboard(root))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/research", nil))
	var view struct {
		DailyQuality     researchQualityView     `json:"dailyQuality"`
		ResearchWorkflow researchWorkView        `json:"researchWorkflow"`
		Report           researchDashboardReport `json:"report"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &view) != nil {
		t.Fatal("saved v9 snapshot rejected", response.Code)
	}
	if view.Report.ExperimentCount != 174 || !view.ResearchWorkflow.Available || len(view.ResearchWorkflow.Tasks) != 6 {
		t.Fatal("saved historical/workflow facts lost")
	}
	if !view.DailyQuality.Available || view.DailyQuality.Status != "NO_VERIFIED_OBSERVATIONS" {
		t.Fatalf("v9 quality unavailable: %+v", view.DailyQuality)
	}
	if view.DailyQuality.Training || view.DailyQuality.Execution || view.DailyQuality.OOS || view.DailyQuality.Live {
		t.Fatal("quality view granted authority")
	}
}

func dailyV9CopiedConsoleFixture(t *testing.T) string {
	t.Helper()
	source, root := dailyV9ConsoleFixture(t), t.TempDir()
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(root, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("fixture must contain regular files")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func dailyV9ConsoleResponse(t *testing.T, root string) struct {
	Quality researchQualityView `json:"dailyQuality"`
	Work    researchWorkView    `json:"researchWorkflow"`
} {
	t.Helper()
	response := httptest.NewRecorder()
	researchConsoleHandler(researchConsoleDashboard(root)).ServeHTTP(response, httptest.NewRequest("GET", "/api/research", nil))
	var value struct {
		Quality researchQualityView `json:"dailyQuality"`
		Work    researchWorkView    `json:"researchWorkflow"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &value) != nil {
		t.Fatal("research API failed", response.Code)
	}
	return value
}

func TestResearchDailyV9QuestionsHavePublishedRoleProvenance(t *testing.T) {
	root := dailyV9CopiedConsoleFixture(t)
	value := dailyV9ConsoleResponse(t, root)
	diagnostic := value.Work.Diagnostics
	if diagnostic == nil || !diagnostic.Available || len(diagnostic.Questions) != 2 || len(diagnostic.References) != 1 || diagnostic.References[0].ID != "VSC1" {
		t.Fatalf("published questions unavailable: %+v", diagnostic)
	}
	if !validResearchHash(diagnostic.ContextSHA) || !validResearchHash(diagnostic.ReceiptSHA) || diagnostic.Training || diagnostic.Execution || diagnostic.OOS || diagnostic.Live {
		t.Fatal("unbound or promoting questions")
	}
	ids := map[string]bool{}
	for _, question := range diagnostic.Questions {
		if ids[question.ID] || question.Diagnostic != "VSC1" || len(question.Roles) != 5 || !validResearchHash(question.Context) {
			t.Fatal("question identity or role scope")
		}
		ids[question.ID] = true
		for _, role := range question.Roles {
			raw, err := os.ReadFile(filepath.Join(root, "research/lab-work/results", role.JobID, "report.json"))
			if err != nil || qualityHash(raw) != role.ReportSHA {
				t.Fatal("question not bound to retained role report")
			}
		}
	}
}

func TestResearchDailyV9DamagedPublicationClearsQualityAndQuestions(t *testing.T) {
	for _, mode := range []string{"context", "missing context", "receipt version", "new runs", "missing flag", "ambiguous", "review gate", "question context"} {
		t.Run(mode, func(t *testing.T) {
			root := dailyV9CopiedConsoleFixture(t)
			files, err := filepath.Glob(filepath.Join(root, "research/scheduled/release-runs/*/report.json"))
			if err != nil || len(files) != 1 {
				t.Fatal("fixture receipt")
			}
			file := files[0]
			raw, _ := os.ReadFile(file)
			var receipt map[string]any
			_ = json.Unmarshal(raw, &receipt)
			contextFile := filepath.Join(filepath.Dir(file), "diagnostic-context.json")
			switch mode {
			case "context":
				_ = os.WriteFile(contextFile, []byte("{}"), 0600)
			case "missing context":
				_ = os.Remove(contextFile)
			case "receipt version":
				receipt["version"] = 10
			case "new runs":
				receipt["new_experiment_runs"] = 1
			case "missing flag":
				delete(receipt, "validated_oos")
			case "ambiguous":
				other := filepath.Join(filepath.Dir(filepath.Dir(file)), strings.Split(filepath.Base(filepath.Dir(file)), "-")[0]+"-duplicate", "report.json")
				// Keep the same day prefix required by the reader's bounded lookup.
				var header struct {
					Day string `json:"as_of"`
				}
				_ = json.Unmarshal(raw, &header)
				other = filepath.Join(filepath.Dir(filepath.Dir(file)), header.Day+"-duplicate", "report.json")
				_ = os.MkdirAll(filepath.Dir(other), 0700)
				_ = os.WriteFile(other, raw, 0600)
			case "review gate", "question context":
				original, _ := os.ReadFile(contextFile)
				var context map[string]any
				_ = json.Unmarshal(original, &context)
				review := context["reviews"].([]any)[0].(map[string]any)
				if mode == "review gate" {
					review["training_eligible"] = true
				} else {
					context["open_questions"].([]any)[0].(map[string]any)["source_context_id"] = strings.Repeat("f", 64)
				}
				changed, _ := json.Marshal(context)
				_ = os.WriteFile(contextFile, changed, 0600)
				receipt["diagnostic_context_sha256"] = qualityHash(changed)
			}
			if mode != "ambiguous" {
				changed, _ := json.Marshal(receipt)
				_ = os.WriteFile(file, changed, 0600)
			}
			value := dailyV9ConsoleResponse(t, root)
			if mode != "question context" && value.Quality.Available {
				t.Fatal("damaged publication shown as verified quality")
			}
			if value.Work.Diagnostics != nil && (value.Work.Diagnostics.Available || len(value.Work.Diagnostics.Questions) != 0) {
				t.Fatal("damaged publication retained questions")
			}
		})
	}
}

func TestResearchDailyV9RehashedRoleCannotRewritePublishedQuestion(t *testing.T) {
	for _, mode := range []string{"action", "authority", "reference", "invalid context"} {
		t.Run(mode, func(t *testing.T) {
			root := dailyV9CopiedConsoleFixture(t)
			statusFile := filepath.Join(root, "research/lab-work/status.json")
			raw, _ := os.ReadFile(statusFile)
			var status map[string]any
			_ = json.Unmarshal(raw, &status)
			for _, item := range status["tasks"].([]any) {
				task := item.(map[string]any)
				if task["role"] != "Strategy Critic" {
					continue
				}
				path := filepath.Join(root, "research/lab-work/results", task["id"].(string), "report.json")
				raw, _ := os.ReadFile(path)
				var report map[string]any
				_ = json.Unmarshal(raw, &report)
				switch mode {
				case "action":
					report["diagnostic_questions"].([]any)[0].(map[string]any)["next_action"] = "forged next action"
				case "authority":
					report["training_eligible"] = true
				case "reference":
					report["diagnostic_references"].([]any)[0].(map[string]any)["evidence_sha256"] = strings.Repeat("f", 64)
				case "invalid context":
					report["diagnostic_context_sha256"] = "invalid"
				}
				changed, _ := json.Marshal(report)
				_ = os.WriteFile(path, changed, 0600)
				task["report_sha256"] = qualityHash(changed)
			}
			changed, _ := json.Marshal(status)
			_ = os.WriteFile(statusFile, changed, 0600)
			value := dailyV9ConsoleResponse(t, root)
			if value.Work.Diagnostics != nil && (value.Work.Diagnostics.Available || len(value.Work.Diagnostics.Questions) != 0) {
				t.Fatal("rehashed role rewrote a published question")
			}
		})
	}
}

func TestResearchDailyV9HistoricalRoleIsNotCurrentQuestionProvenance(t *testing.T) {
	root := dailyV9CopiedConsoleFixture(t)
	file := filepath.Join(root, "research/lab-work/status.json")
	raw, _ := os.ReadFile(file)
	var status map[string]any
	_ = json.Unmarshal(raw, &status)
	for _, item := range status["tasks"].([]any) {
		task := item.(map[string]any)
		if task["role"] != "Strategy Critic" {
			continue
		}
		path := filepath.Join(root, "research/lab-work/results", task["id"].(string), "report.json")
		raw, _ := os.ReadFile(path)
		var report map[string]any
		_ = json.Unmarshal(raw, &report)
		report["diagnostic_context_sha256"] = strings.Repeat("a", 64)
		changed, _ := json.Marshal(report)
		_ = os.WriteFile(path, changed, 0600)
		task["report_sha256"] = qualityHash(changed)
	}
	changed, _ := json.Marshal(status)
	_ = os.WriteFile(file, changed, 0600)
	value := dailyV9ConsoleResponse(t, root)
	if !value.Work.Available || value.Work.Diagnostics == nil || !value.Work.Diagnostics.Available {
		t.Fatal("historical task summary lost")
	}
	for _, question := range value.Work.Diagnostics.Questions {
		if len(question.Roles) != 4 {
			t.Fatal("historical role counted as current provenance")
		}
	}
}

func TestResearchDailyV9ConsoleNeverReadsBrokerOrMutatesRisk(t *testing.T) {
	root := dailyV9CopiedConsoleFixture(t)
	engine, broker := inspectionEngine(t)
	before := inspectionFiles(t, engine.statePath)
	dashboard := researchConsoleDashboard(root)
	dashboard.eng, dashboard.br = engine, broker
	handler := researchConsoleHandler(dashboard)
	for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, "/api/research", nil))
		if method == "GET" && response.Code != 200 || method != "GET" && response.Code != 405 {
			t.Fatal("console method contract", method, response.Code)
		}
	}
	if broker.reads != 0 || len(broker.requests) != 0 || !reflect.DeepEqual(before, inspectionFiles(t, engine.statePath)) {
		t.Fatal("console changed account/risk or called broker")
	}
}

func TestResearchDailyV9ActualConsoleBrowser(t *testing.T) {
	root, script, node, out := os.Getenv("DCI1_CONSOLE_FIXTURE"), os.Getenv("DCI1_BROWSER_SCRIPT"), os.Getenv("DCI1_BROWSER_NODE"), os.Getenv("DCI1_BROWSER_OUTPUT")
	if script == "" {
		t.Skip("explicit isolated browser acceptance required")
	}
	if root == "" || node == "" || out == "" {
		t.Fatal("incomplete browser inputs")
	}
	dashboard := researchConsoleDashboard(root)
	engine, broker := inspectionEngine(t)
	dashboard.eng, dashboard.br = engine, broker
	before := inspectionFiles(t, engine.statePath)
	server := httptest.NewServer(researchConsoleHandler(dashboard))
	defer server.Close()
	command := exec.Command(node, script, server.URL, out)
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("actual v9 console browser", err)
	}
	if broker.reads != 0 || len(broker.requests) != 0 || !reflect.DeepEqual(before, inspectionFiles(t, engine.statePath)) {
		t.Fatal("browser touched broker/risk/account")
	}
}

func TestResearchDailyV9ReferenceMembership(t *testing.T) {
	for _, mode := range []string{"registered", "unregistered empty evidence", "different evidence", "duplicate review"} {
		t.Run(mode, func(t *testing.T) {
			root := dailyV9ConsoleFixture(t)
			files, err := filepath.Glob(filepath.Join(root, "research/scheduled/release-runs/*/diagnostic-context.json"))
			if err != nil || len(files) != 1 {
				t.Fatal("publication fixture")
			}
			raw, _ := os.ReadFile(files[0])
			var document map[string]any
			if json.Unmarshal(raw, &document) != nil {
				t.Fatal("context fixture")
			}
			review := document["reviews"].([]any)[0].(map[string]any)
			switch mode {
			case "unregistered empty evidence":
				review["diagnostic_id"] = "UNREGISTERED"
				review["evidence_sha256"] = ""
				for _, item := range review["hypotheses"].([]any) {
					item.(map[string]any)["diagnostic_id"] = "UNREGISTERED"
				}
				for _, item := range document["open_questions"].([]any) {
					item.(map[string]any)["diagnostic_id"] = "UNREGISTERED"
				}
			case "different evidence":
				review["evidence_sha256"] = strings.Repeat("f", 64)
			case "duplicate review":
				document["reviews"] = []any{review, review}
			}
			changed, _ := json.Marshal(document)
			var publication researchDiagnosticPublication
			if json.Unmarshal(changed, &publication) != nil {
				t.Fatal("context decoding")
			}
			questions, ok := volumeQuestions(&publication)
			if ok != (mode == "registered") || mode == "registered" && len(questions) != 2 {
				t.Fatal("review membership/evidence gate", mode, ok)
			}
		})
	}
}
