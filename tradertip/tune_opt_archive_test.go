package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func TestOptimizerArchiveHTTPBindsAvailableHistory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	archiveDir := filepath.Join(root, "archive")
	write := func(name string, raw []byte) {
		t.Helper()
		path := filepath.Join(archiveDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) []byte {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	profileRaw, history, _ := basketRequestFixture(t)
	profile, err := parseBasketResearchDeclaration(profileRaw)
	if err != nil {
		t.Fatal(err)
	}
	at := history[0].Candles[0].Begin
	day := at.Format(time.DateOnly)
	profile.Calendar = encode(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{{
		Day: day, KnownAt: at.Add(-time.Hour), PublishedAt: at.Add(-time.Hour), SourceURL: "https://example.test/calendar",
		SourceSHA256: researchstore.Hash([]byte("calendar fixture")),
		Phases:       []sessioncalendar.Phase{{From: at, Until: at.Add(2 * time.Hour), Mode: sessioncalendar.Continuous}},
	}}})
	profileRaw = encode(profile)
	stockRaw := []byte(`{"stocks":[{"ticker":"A","lot":1}]}`)
	manifest, bundle, id := basketRegistrySource(t)
	session := encode(basketSessionRequest{Schema: "basket-research-session-v1", Mode: "BACKTEST", Store: "registry",
		SourceArchive: "source.tar.gz", SourceManifest: "source.json", CodeID: id})
	var tape strings.Builder
	for minute := 0; minute < 5; minute++ {
		fmt.Fprintf(&tape, "%s\t100\t100\t100\t100\t200000\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n",
			at.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339))
	}
	asOf := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, optMSK)
	receipt := encode(map[string]any{"asOf": asOf, "calendarDays": 90, "sourceSHA256": id,
		"configSHA256": researchstore.Hash(stockRaw), "sessionSHA256": researchstore.Hash(session), "profileSHA256": researchstore.Hash(profileRaw),
		"files": map[string]any{"A/" + day: map[string]string{"admittedSHA256": researchstore.Hash([]byte(tape.String()))}}})
	write("registration.json", receipt)
	write("research-inputs.json", profileRaw)
	write("selected-stocks.json", stockRaw)
	write("session.json", session)
	write("source.json", manifest)
	write("source.tar.gz", bundle)
	file := filepath.Join("selected-bars", at.Format("2006/01/02"), "A.txt")
	write(file, []byte(tape.String()))
	// An additional, unregistered day is ignored.
	write(filepath.Join("selected-bars", at.AddDate(0, 0, -1).Format("2006/01/02"), "A.txt"), []byte("unregistered\n"))
	archive, err := loadOptimizerArchive(archiveDir, id, asOf)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{optArchive: archive, tuneDataDir: filepath.Join(root, "trading"), stocks: []Stock{{Ticker: "FESH"}}}
	loaded, warnings := optLoadData(context.Background(), d, 90, nil, nil)
	if len(warnings) != 0 || len(loaded) != 1 || loaded[0].ticker != "A" || len(loaded[0].candles) != 1 {
		t.Fatal("wrong source or unregistered data loaded", loaded, warnings)
	}
	no := httptest.NewRecorder()
	d.apiTuneOptStartHandler(no, httptest.NewRequest(http.MethodPost, "/api/tune/opt", strings.NewReader(`{"days":91,"top":1}`)))
	if no.Code != http.StatusConflict {
		t.Fatal("out-of-range history was admitted", no.Code, no.Body.String())
	}
	for _, names := range []string{`["ИИ2-модуль"]`, `["моментум","моментум"]`} {
		invalid := httptest.NewRecorder()
		d.apiTuneOptStartHandler(invalid, httptest.NewRequest(http.MethodPost, "/api/tune/opt",
			strings.NewReader(`{"days":90,"top":1,"strategies":`+names+`}`)))
		if invalid.Code != http.StatusBadRequest {
			t.Fatal("invalid strategy selection entered the archive optimizer", invalid.Code, invalid.Body.String())
		}
	}
	write(file, []byte(tape.String()+"changed"))
	start := httptest.NewRecorder()
	d.apiTuneOptStartHandler(start, httptest.NewRequest(http.MethodPost, "/api/tune/opt", strings.NewReader(`{"days":90,"top":1,"strategies":["моментум"]}`)))
	if start.Code != http.StatusOK {
		t.Fatal("job was not queued", start.Code, start.Body.String())
	}
	deadline := time.Now().Add(4 * time.Second)
	for d.optJobP().busy() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	st, err := readStoredOptimizerRun(d.tuneDataDir, "")
	if err != nil || st == nil || st.Running || st.Source == nil || st.Source.ID != researchstore.Hash(receipt) ||
		!strings.Contains(st.Error, "свечи отличаются от зарегистрированных") || st.Best != nil {
		t.Fatal("altered data admitted or source missing", st, err)
	}
	if st.Configuration == nil || strings.Join(st.Configuration.Strategies, ",") != "моментум" {
		t.Fatal("archived job lost its requested strategy", st.Configuration)
	}
	write(file, []byte(tape.String()))
	t.Run("retry_after_report_write_failure", func(t *testing.T) {
		active, provider := tuneTestDashboard(t)
		active.optArchive = archive
		version := provider.SnapshotTable().Version
		previousID := completeOptimizerRun(t, active, "previous report")
		previous := readOptimizerAPI(t, active, "?runId="+previousID)

		job, ctx, err := active.claimOptimizerJob(21, 1, defaultOptCfg())
		if err != nil {
			t.Fatal(err)
		}
		job.reports = optimizerReportSyncFailure{job.runStore}
		job.st.Best = &optRes{Valid: true, Desc: "staged report"}
		if err := job.publishTerminal(ctx, active.tuneDataDir); err == nil {
			t.Fatal("synthetic report persistence failure was ignored")
		}
		id := job.snapshot().RunID
		raw, err := readOptimizerFile(active.tuneDataDir, optimizerRunFile(id, "report.json"))
		var staged optimizerRunResult
		if err != nil || decodeOptimizerRun(raw, &staged) != nil || staged.ReportSHA256 == "" {
			t.Fatal("staged result missing", err)
		}

		w := httptest.NewRecorder()
		active.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
		var view struct {
			optState
			CanRetry bool `json:"canRetry"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &view); w.Code != http.StatusOK || err != nil ||
			view.RunID != id || !view.Interrupted || !view.CanRetry || view.Best != nil ||
			view.ReportSHA256 != "" || !strings.Contains(view.Error, "directory sync failure") {
			t.Fatal("same dashboard did not offer recovery with the persistence error", w.Code, w.Body.String(), err)
		}
		if _, err := active.applyOpt(id); err == nil {
			t.Fatal("staged report became a proposal before recovery")
		}
		w = httptest.NewRecorder()
		active.handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/tune/opt/retry",
			strings.NewReader(`{"runId":"`+id+`"}`)))
		var retry struct {
			RunID     string
			Recovered bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &retry); w.Code != http.StatusOK || err != nil ||
			retry.RunID != id || !retry.Recovered {
			t.Fatal("retry did not recover the original report", w.Code, w.Body.String(), err)
		}
		recovered := readOptimizerAPI(t, active, "")
		if recovered.RunID != id || recovered.Interrupted || recovered.Running || recovered.Error != "" ||
			recovered.ReportSHA256 != staged.ReportSHA256 || recovered.Best == nil || recovered.Best.Desc != "staged report" {
			t.Fatal("recovered result lost its identity or retained the old error", recovered)
		}
		if _, err := active.applyOpt(id); err != nil {
			t.Fatal("recovered report could not be saved for research", err)
		}
		if prior := readOptimizerAPI(t, active, "?runId="+previousID); !reflect.DeepEqual(prior, previous) ||
			provider.SnapshotTable().Version != version {
			t.Fatal("recovery changed the previous report or the active policy")
		}
	})
	for _, staged := range []bool{false, true} {
		t.Run(fmt.Sprintf("retry_after_process_death/staged_%t", staged), func(t *testing.T) {
			process, interruptedID := startOptimizerCrashProcess(t, d.tuneDataDir, staged, archiveDir)
			if err := process.Process.Kill(); err != nil || process.Wait() == nil {
				t.Fatal("worker did not exit at the interruption point", err)
			}
			restored := &dashboard{optArchive: archive, tuneDataDir: d.tuneDataDir}
			request := func(target *dashboard, id string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				target.handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/tune/opt/retry",
					strings.NewReader(`{"runId":"`+id+`"}`)))
				return w
			}
			interrupted := httptest.NewRecorder()
			restored.apiTuneOptStateHandler(interrupted, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
			var view struct {
				optState
				CanRetry bool `json:"canRetry"`
			}
			if err := json.Unmarshal(interrupted.Body.Bytes(), &view); err != nil || !view.Interrupted || !view.CanRetry ||
				view.RunID != interruptedID || view.Configuration == nil || view.Configuration.RandomSeed == "" ||
				view.Configuration.SearchObjective != optSearchNetCapital || view.Best != nil {
				t.Fatal("interrupted run did not retain retry inputs", interrupted.Body.String(), err)
			}
			cfg := defaultOptCfg()
			cfg.OptDays++
			cfg.RandomSeed = "17"
			cfg.SearchObjective = optSearchGrossEdge
			if err := saveOptCfg(cfg, archive.configDir); err != nil {
				t.Fatal(err)
			}
			changed := *archive
			changed.view.ID = researchstore.Hash([]byte("different archive"))
			refused := request(&dashboard{optArchive: &changed, tuneDataDir: d.tuneDataDir}, interruptedID)
			if refused.Code != http.StatusConflict || !strings.Contains(refused.Body.String(), "тот же зарегистрированный архив") {
				t.Fatal("retry used a different archive", refused.Code, refused.Body.String())
			}
			withLimits := &dashboard{optArchive: archive, tuneDataDir: d.tuneDataDir, eng: newExecutionTestEngine(
				EngineConfig{MaxShare: .005}, &dayOrderTestBroker{}, nil, risk.New(risk.DefaultConfig()), execution.CostModel{}, false)}
			refused = request(withLimits, interruptedID)
			if refused.Code != http.StatusConflict || !strings.Contains(refused.Body.String(), "лимиты песочницы изменились") {
				t.Fatal("retry used different risk limits", refused.Code, refused.Body.String())
			}
			accepted := request(restored, interruptedID)
			var next struct {
				RunID     string
				Recovered bool
			}
			if err := json.Unmarshal(accepted.Body.Bytes(), &next); err != nil {
				t.Fatal("retry response", accepted.Code, accepted.Body.String(), err)
			}
			if staged {
				if accepted.Code != http.StatusOK || !next.Recovered || next.RunID != interruptedID || restored.optJob != nil {
					t.Fatal("verified staged report started a redundant calculation", accepted.Code, accepted.Body.String())
				}
				current, err := readStoredOptimizerRun(d.tuneDataDir, "")
				if err != nil || current == nil || current.RunID != interruptedID || current.Interrupted ||
					current.ReportSHA256 == "" || current.Best == nil || current.Best.Desc != "report awaiting publication" ||
					!reflect.DeepEqual(current.Configuration, view.Configuration) {
					t.Fatal("recovery lost the original result or version", current, err)
				}
				if again := request(restored, interruptedID); again.Code != http.StatusConflict {
					t.Fatal("retry of the completed result started again", again.Code, again.Body.String())
				}
				return
			}
			if accepted.Code != http.StatusAccepted || next.Recovered || !validOptimizerRunID(next.RunID) || next.RunID == interruptedID {
				t.Fatal("retry did not register a new run", accepted.Code, accepted.Body.String())
			}
			if again := request(restored, interruptedID); again.Code != http.StatusConflict {
				t.Fatal("duplicate retry started", again.Code, again.Body.String())
			}
			deadline := time.Now().Add(12 * time.Second)
			for restored.optJobP().busy() && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			current, err := readStoredOptimizerRun(d.tuneDataDir, "")
			if err != nil || current == nil || current.RunID != next.RunID || current.RetryOf != interruptedID ||
				current.Interrupted || current.ReportSHA256 == "" || current.Days != 21 || current.Best != nil ||
				!reflect.DeepEqual(current.Configuration, view.Configuration) || !reflect.DeepEqual(current.Source, view.Source) ||
				!strings.Contains(current.Error, "найдено 1 сессий") {
				t.Fatal("retry did not recalculate the original selection", current, err)
			}
			original, err := readStoredOptimizerRun(d.tuneDataDir, interruptedID)
			if err != nil || original == nil || !original.Interrupted || original.ReportSHA256 != "" || original.Best != nil ||
				!reflect.DeepEqual(original.Configuration, view.Configuration) {
				t.Fatal("retry changed the original interrupted version", original, err)
			}
		})
	}
}
