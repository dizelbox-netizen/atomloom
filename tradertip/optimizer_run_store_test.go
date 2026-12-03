package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/execution"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

func TestOptimizerSandboxLimitsArePartOfRunAndEverySimulation(t *testing.T) {
	tuneRoot := t.TempDir()
	pro := proactive.DefaultCfg()
	pro.Enabled, pro.MaxTradesPerDay = true, 8
	rc := risk.DefaultConfig()
	rc.MaxPosShare, rc.PerTradeRisk, rc.MaxDailyLoss = .05, .008, .02
	cost := execution.CostModel{CommissionPct: .0007, SpreadPct: .0004, SlippagePct: .0003}
	e := newExecutionTestEngine(EngineConfig{MaxShare: .005, MinPositionValue: 1000, MaxEntriesDay: 50,
		MaxOrderShare: .10, MaxDailyLosers: 8, Proactive: proactive.NewIsolated(pro)}, &dayOrderTestBroker{}, nil, risk.New(rc), cost, false)
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	d := &dashboard{eng: e, tuneDataDir: tuneRoot}
	id := completeOptimizerRun(t, d, "sandbox fixture")
	restart := &dashboard{tuneDataDir: tuneRoot}
	saved := readOptimizerAPI(t, restart, "?runId="+id)
	limits := saved.SandboxLimits
	if saved.RunID != id || limits == nil || limits.SimulationVersion == 0 || limits.EntriesPerDay != 8 || limits.MaxDailyLosingCloses != 8 || limits.AdaptiveScale != .02 || limits.AdaptiveStreak != 2 {
		t.Fatalf("registered controls disappeared: %+v", limits)
	}
	wrong := gridBaseCombo()
	wrong.MaxPosShare, wrong.AdvScale, wrong.MaxDailyLoss = .20, .70, .10
	wrong.ATRStopK, wrong.ATRTakeK, wrong.ATRTrailK, wrong.MarketRegimeGate = 1, 2, 1, 1
	for _, c := range []gridCombo{wrong, optVoteCombo([]optRes{{Cfg: wrong}})} {
		p := limits.params(c, 1e6)
		if p.Initial != 1e6 || p.Risk.MaxPosShare != .05 || p.MaxLongOrderCapitalShare != .005 || p.AdvScale != .02 || p.Risk.MaxDailyLoss != .02 ||
			p.MaxAcceptedEntriesDay != 8 || p.MaxDailyLosingCloses != 8 || p.MinPositionRub != 1000 || p.Cost != cost {
			t.Fatal("candidate changed registered controls", p.Risk, p.Cost)
		}
		if p.EntryCooldownTime != time.Duration(c.Cooldown)*optimizerCandleDuration || p.LossCooldownTime != time.Duration(c.LossCooldown)*optimizerCandleDuration ||
			p.Cooldown != 0 || p.LossCooldown != 0 || p.ATRStopK != 0 || p.ATRTakeK != 0 || p.ATRTrailK != 0 || p.MarketRegimeGate != 0 {
			t.Fatal("candidate retained simulation-only settings", p)
		}
	}
	legacy := *limits
	legacy.SimulationVersion = 0
	if p := legacy.params(wrong, 1e6); p.ATRStopK != wrong.ATRStopK || p.Cooldown != wrong.Cooldown || p.EntryCooldownTime != 0 {
		t.Fatal("historical simulation settings changed", p)
	}
	startPath, err := optimizerPath(tuneRoot, optimizerRunFile(id, "start.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(startPath)
	if err != nil {
		t.Fatal(err)
	}
	start, err := parseOptimizerRunStart(raw, id)
	if err != nil {
		t.Fatal(err)
	}
	changed := *limits
	changed.MaxDailyLosingCloses = 7
	saved.SandboxLimits = &changed
	if optimizerRunMatchesStart(start, saved) {
		t.Fatal("report matched start with different cap on losing closes")
	}
}

func completeOptimizerRun(t *testing.T, d *dashboard, label string) string {
	t.Helper()
	job, ctx, err := d.claimOptimizerJob(20, 2, defaultOptCfg())
	if err != nil {
		t.Fatal(err)
	}
	job.st.Best = &optRes{Valid: true, Desc: label, PnL: 24, N: 3}
	if err := job.publishTerminal(ctx, d.tuneDataDir); err != nil {
		t.Fatal(err)
	}
	return job.snapshot().RunID
}

func readOptimizerAPI(t *testing.T, d *dashboard, query string) optState {
	t.Helper()
	w := httptest.NewRecorder()
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state"+query, nil))
	var state optState
	if err := json.Unmarshal(w.Body.Bytes(), &state); w.Code != http.StatusOK || err != nil {
		t.Fatal("optimizer state API", w.Code, w.Body.String(), err)
	}
	return state
}

func readOptimizerHistoryAPI(t *testing.T, d *dashboard, query string) optimizerRunHistory {
	t.Helper()
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/runs"+query, nil))
	var archive optimizerRunHistory
	if err := json.Unmarshal(w.Body.Bytes(), &archive); w.Code != http.StatusOK || err != nil || archive.Runs == nil {
		t.Fatal("optimizer archive API", w.Code, w.Body.String(), err)
	}
	return archive
}

type optimizerReportSyncFailure struct{ store *optimizerRunStore }

func (w optimizerReportSyncFailure) Save(state optState) error {
	if _, err := w.store.writeReport(state); err != nil {
		return err
	}
	return errors.New("synthetic directory sync failure after rename")
}

func TestOptimizerRunReportedWriteFailurePreventsProposalUntilNewRun(t *testing.T) {
	d, provider := tuneTestDashboard(t)
	job, ctx, err := d.claimOptimizerJob(20, 2, defaultOptCfg())
	if err != nil {
		t.Fatal(err)
	}
	job.reports = optimizerReportSyncFailure{job.runStore}
	job.st.Best = &optRes{Valid: true, Desc: "partially committed"}
	if err := job.publishTerminal(ctx, d.tuneDataDir); err == nil {
		t.Fatal("report writer failure was swallowed")
	}
	failed := readOptimizerAPI(t, d, "")
	if !failed.Interrupted || failed.Best != nil || failed.ReportSHA256 != "" ||
		!strings.Contains(failed.Error, "directory sync failure") {
		t.Fatal("status must show the interruption and the persistence error without publishing the result", failed)
	}
	if _, err := d.applyOpt(failed.RunID); err == nil {
		t.Fatal("report with an unacknowledged commit became a proposal")
	}

	other := &dashboard{tuneDataDir: d.tuneDataDir, tune: provider}
	recovered := readOptimizerAPI(t, other, "")
	if recovered.RunID != failed.RunID || !recovered.Interrupted || recovered.Best != nil || recovered.ReportSHA256 != "" {
		t.Fatal("a new dashboard accepted an uncommitted report", recovered)
	}
	if _, err := other.applyOpt(failed.RunID); err == nil {
		t.Fatal("a new dashboard saved an uncommitted report as a proposal")
	}
	current := completeOptimizerRun(t, other, "successful retry")
	if got := readOptimizerAPI(t, d, ""); got.RunID != current || got.Error != "" {
		t.Fatal("earlier persistence error masked a newer run", got)
	}
	if _, err := d.applyOpt(current); err != nil {
		t.Fatal("earlier persistence error blocked the newer report", err)
	}
	confirmed := readOptimizerAPI(t, d, "?runId="+failed.RunID)
	if confirmed.Interrupted || confirmed.ReportSHA256 == "" || confirmed.Best == nil || confirmed.Best.Desc != "partially committed" {
		t.Fatal("new run left the verified staged result unpublished", confirmed)
	}
}

func TestOptimizerRunCrashHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_OPT_CRASH_ROOT")
	if root == "" {
		t.Skip("explicit isolated subprocess fixture required")
	}
	d := &dashboard{tuneDataDir: root}
	top := 3
	if archive := os.Getenv("TRADERTIP_OPT_CRASH_ARCHIVE"); archive != "" {
		var err error
		d.optArchive, err = loadOptimizerArchive(archive, "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		top = min(top, len(d.optArchive.view.Tickers))
	}
	job, _, err := d.claimOptimizerJob(21, top, defaultOptCfg())
	if err != nil || !job.beginExecution(*job.snapshot().Configuration) {
		t.Fatal("child could not begin optimizer job", err)
	}
	if os.Getenv("TRADERTIP_OPT_CRASH_AFTER_REPORT") == "true" {
		report := job.snapshot()
		report.Running, report.Phase = false, "готово"
		report.Best = &optRes{Valid: true, Desc: "report awaiting publication", PnL: 24, N: 3}
		if _, err := job.runStore.writeReport(report); err != nil {
			t.Fatal("child could not stage optimizer report", err)
		}
	}
	fmt.Println(job.snapshot().RunID)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestOptimizerRunCrashPreservesVersionsAndRequiresCurrentProposal(t *testing.T) {
	for _, afterReport := range []bool{false, true} {
		name := "during_calculation"
		if afterReport {
			name = "after_report_before_commit"
		}
		t.Run(name, func(t *testing.T) { checkOptimizerRunCrash(t, afterReport) })
	}
}

func TestOptimizerArchiveProposalIsBoundToTheReviewedReport(t *testing.T) {
	d, proposalID := portfolioProposalFixtureConfigured(t, defaultOptCfg(), nil, nil)
	first := readOptimizerAPI(t, d, "")
	if review := optimizerCandidateReview(first); review.Status != "eligible" || first.ReportSHA256 == "" {
		t.Fatalf("the completed report is not eligible: %+v", review)
	}
	before := d.tune.SnapshotTable().Version
	newer := completeOptimizerRun(t, d, "newer report")
	latest := readOptimizerAPI(t, d, "")
	if latest.RunID != newer || latest.ReportSHA256 == first.ReportSHA256 {
		t.Fatal("the new report did not replace the current view")
	}
	post := func(id, hash string, expected int) string {
		t.Helper()
		body := `{"runId":"` + id + `","reportSha256":"` + hash + `"}`
		out := httptest.NewRecorder()
		d.handler().ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/api/tune/opt/apply", strings.NewReader(body)))
		if out.Code != expected {
			t.Fatalf("saving archive: HTTP %d, want %d: %s", out.Code, expected, out.Body.String())
		}
		return out.Body.String()
	}
	post(first.RunID, "", http.StatusConflict)
	post(first.RunID, latest.ReportSHA256, http.StatusConflict)
	post("", first.ReportSHA256, http.StatusBadRequest)
	post(first.RunID, "bad-digest", http.StatusBadRequest)
	command, interrupted := startOptimizerCrashProcess(t, d.tuneDataDir, true)
	killOptimizerCrashProcess(t, command)
	staged, err := readOptimizerFile(d.tuneDataDir, optimizerRunFile(interrupted, "report.json"))
	var receipt optimizerRunResult
	if err != nil || decodeOptimizerRun(staged, &receipt) != nil || receipt.ReportSHA256 == "" {
		t.Fatal("missing staged report prior to recovery", err)
	}
	post(interrupted, receipt.ReportSHA256, http.StatusConflict)
	saved := post(first.RunID, first.ReportSHA256, http.StatusAccepted)
	if !strings.Contains(saved, proposalID) || !strings.Contains(saved, `"applied":false`) {
		t.Fatalf("archive request did not return the existing research proposal: %s", saved)
	}
	archived, err := readPortfolioProposal(d.tuneDataDir, proposalID)
	if err != nil || archived.RunID != first.RunID || archived.ReportSHA256 != first.ReportSHA256 ||
		d.tune.SnapshotTable().Version != before {
		t.Fatalf("saved candidate lost its source report or changed active policy: %+v %v", archived, err)
	}
	if current := readOptimizerAPI(t, d, ""); current.RunID != interrupted || !current.Interrupted || current.ReportSHA256 != "" {
		t.Fatalf("saving an archived report moved the current run: %+v", current)
	}
}

func startOptimizerCrashProcess(t *testing.T, root string, afterReport bool, archive ...string) (*exec.Cmd, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOptimizerRunCrashHelper$")
	command.Env = append(os.Environ(), "TRADERTIP_OPT_CRASH_ROOT="+root,
		"TRADERTIP_OPT_CRASH_AFTER_REPORT="+strconv.FormatBool(afterReport))
	if len(archive) > 0 {
		command.Env = append(command.Env, "TRADERTIP_OPT_CRASH_ARCHIVE="+archive[0])
	}
	command.Stderr = os.Stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	reader := bufio.NewReader(stdout)
	line, err := reader.ReadString('\n')
	crashedID := strings.TrimSpace(line)
	if err != nil || !validOptimizerRunID(crashedID) {
		_ = stdin.Close()
		detail, _ := io.ReadAll(reader)
		t.Fatal("missing child start record", line, string(detail), err)
	}
	raw, err := readOptimizerFile(root, optimizerRunFile(crashedID, "report.json"))
	if err != nil || (raw != nil) != afterReport {
		t.Fatal("child did not reach the requested interruption point", err)
	}
	return command, crashedID
}

func TestOptimizerRunStartupRecoversStagedReport(t *testing.T) {
	d, provider := tuneTestDashboard(t)
	before := provider.SnapshotTable().Version
	oldID := completeOptimizerRun(t, d, "previous version")
	oldReport := readOptimizerAPI(t, d, "?runId="+oldID)
	command, id := startOptimizerCrashProcess(t, d.tuneDataDir, true)
	if recovered, err := recoverOptimizerRun(d.tuneDataDir); recovered != "" || !errors.Is(err, errOptimizerRunBusy) {
		t.Fatalf("startup recovery while writer is active: %q, %v", recovered, err)
	}
	killOptimizerCrashProcess(t, command)
	if state := readOptimizerAPI(t, d, ""); state.RunID != id || !state.Interrupted {
		t.Fatal("read-only status published the staged report", state)
	}
	name := optimizerRunFile(id, "report.json")
	report, err := readOptimizerFile(d.tuneDataDir, name)
	var receipt optimizerRunResult
	if err != nil || decodeOptimizerRun(report, &receipt) != nil {
		t.Fatal("invalid staged fixture", err)
	}
	if recovered, err := recoverOptimizerRun(d.tuneDataDir); recovered != id || err != nil {
		t.Fatalf("startup recovery: %q, %v", recovered, err)
	}
	restored := readOptimizerAPI(t, d, "")
	if restored.RunID != id || restored.Interrupted || restored.Running || restored.ReportSHA256 != receipt.ReportSHA256 ||
		restored.Best == nil || restored.Best.Desc != "report awaiting publication" {
		t.Fatal("startup lost the staged result or replaced its identity", restored)
	}
	if actual, err := readOptimizerFile(d.tuneDataDir, name); err != nil || !bytes.Equal(report, actual) {
		t.Fatal("recovery changed the staged report", err)
	}
	if prior := readOptimizerAPI(t, d, "?runId="+oldID); prior.ReportSHA256 != oldReport.ReportSHA256 {
		t.Fatal("recovery changed an older report", prior)
	}
	name = optimizerRunFile(id, "commit.json")
	commit, err := readOptimizerFile(d.tuneDataDir, name)
	if err != nil || len(commit) == 0 {
		t.Fatal("recovery did not write a commit", err)
	}
	if recovered, err := recoverOptimizerRun(d.tuneDataDir); recovered != "" || err != nil {
		t.Fatalf("repeated startup recovery: %q, %v", recovered, err)
	}
	if actual, err := readOptimizerFile(d.tuneDataDir, name); err != nil || !bytes.Equal(commit, actual) {
		t.Fatal("repeated startup changed the commit", err)
	}
	if provider.SnapshotTable().Version != before {
		t.Fatal("recovery changed the active trading parameters")
	}
	if _, err := os.Stat(filepath.Join(d.tuneDataDir, "tune", "policy-proposals")); !os.IsNotExist(err) {
		t.Fatal("recovery created a trading proposal", err)
	}
}

func TestOptimizerRunStartupRejectsIncompleteOrChangedArtifacts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *optimizerRunResult)
	}{
		{name: "no report"},
		{name: "start checksum", change: func(_ *testing.T, result *optimizerRunResult) { result.StartSHA256 = "changed" }},
		{name: "report checksum", change: func(_ *testing.T, result *optimizerRunResult) { result.ReportSHA256 = "changed" }},
		{name: "configuration, with recomputed checksum", change: func(t *testing.T, result *optimizerRunResult) {
			var st optState
			if err := json.Unmarshal(result.Report, &st); err != nil {
				t.Fatal(err)
			}
			st.Configuration.MaxRuns++
			raw, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			result.Report, result.ReportSHA256 = raw, researchstore.Hash(raw)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			command, id := startOptimizerCrashProcess(t, root, tc.change != nil)
			killOptimizerCrashProcess(t, command)
			var damaged []byte
			path, err := optimizerPath(root, optimizerRunFile(id, "report.json"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.change != nil {
				raw, err := os.ReadFile(path)
				var result optimizerRunResult
				if err != nil || decodeOptimizerRun(raw, &result) != nil {
					t.Fatal("invalid staged fixture", err)
				}
				tc.change(t, &result)
				damaged, err = json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, damaged, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if recovered, err := recoverOptimizerRun(root); recovered != "" || (err != nil) != (tc.change != nil) {
				t.Fatalf("startup accepted a missing or changed report: %q, %v", recovered, err)
			}
			if state, err := readOptReport(root); err != nil || state == nil || state.RunID != id || !state.Interrupted {
				t.Fatal("the run did not remain interrupted", state, err)
			}
			if tc.change != nil {
				if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(damaged, actual) {
					t.Fatal("recovery changed the report that failed validation", err)
				}
				d := &dashboard{tuneDataDir: root}
				if next := completeOptimizerRun(t, d, "clean recalculation"); next == id {
					t.Fatal("recalculation reused the invalid run ID")
				}
				if archived := readOptimizerAPI(t, d, "?runId="+id); !archived.Interrupted || archived.Best != nil || archived.ReportSHA256 != "" {
					t.Fatal("new run published the invalid archive", archived)
				}
				if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(damaged, actual) {
					t.Fatal("new run changed the invalid archive", err)
				}
			}
		})
	}
}

func killOptimizerCrashProcess(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("optimizer subprocess exited successfully")
	}
}

func checkOptimizerRunCrash(t *testing.T, afterReport bool) {
	t.Helper()
	d, provider := tuneTestDashboard(t)
	before := provider.SnapshotTable().Version
	firstID := completeOptimizerRun(t, d, "first")
	first := readOptimizerAPI(t, d, "")
	if first.RunID != firstID || first.ReportSHA256 == "" || first.Best == nil || first.Best.PnL != 24 {
		t.Fatal("terminal report lost its ID, metric or checksum", first)
	}
	command, crashedID := startOptimizerCrashProcess(t, d.tuneDataDir, afterReport)
	if crashedID == firstID {
		t.Fatal("new optimizer reused an existing run identity")
	}
	// Even a dashboard retaining the old completed job sees the durable head
	// from the CLI process. A competing start and candidate save are refused.
	running := readOptimizerAPI(t, d, "")
	if !running.Running || !running.ExternalRun || running.Interrupted || running.RunID != crashedID || running.Best != nil || running.Days != 21 {
		t.Fatal("other process was hidden by the previous report", running)
	}
	other := &dashboard{tuneDataDir: d.tuneDataDir, tune: provider}
	explicit := readOptimizerAPI(t, other, "?runId="+crashedID)
	if !explicit.Running || !explicit.ExternalRun || explicit.Interrupted || explicit.RunID != crashedID {
		t.Fatal("lookup by ID reported the active run as interrupted", explicit)
	}
	if _, _, err := other.claimOptimizerJob(22, 3, defaultOptCfg()); !errors.Is(err, errOptimizerRunBusy) {
		t.Fatal("second worker entered the same store", err)
	}
	if _, err := other.applyOpt(firstID); !errors.Is(err, errOptimizerRunBusy) {
		t.Fatal("stale report could be saved during a new run", err)
	}
	killOptimizerCrashProcess(t, command)
	if commit, err := readOptimizerFile(d.tuneDataDir, optimizerRunFile(crashedID, "commit.json")); err != nil || commit != nil {
		t.Fatal("interrupted run published a commit receipt", err)
	}
	interrupted := readOptimizerAPI(t, other, "")
	if interrupted.RunID != crashedID || !interrupted.Interrupted || interrupted.Running || interrupted.Best != nil || interrupted.Error == "" {
		t.Fatal("restart did not identify the unfinished run", interrupted)
	}
	archived := readOptimizerAPI(t, other, "?runId="+firstID)
	if archived.ReportSHA256 != first.ReportSHA256 || archived.Best == nil || archived.Best.Desc != "first" {
		t.Fatal("crash changed the older sealed report", archived)
	}
	history := readOptimizerHistoryAPI(t, other, "")
	if len(history.Runs) != 2 || history.Runs[0].ID != crashedID || history.Runs[1].ID != firstID || history.NextBefore != "" {
		t.Fatal("the version list did not retain the interrupted and sealed runs", history)
	}
	for _, id := range []string{firstID, crashedID, ""} {
		if _, err := other.applyOpt(id); err == nil {
			t.Fatal("interrupted run allowed a proposal", id)
		}
	}
	stagedName := optimizerRunFile(crashedID, "report.json")
	staged, err := readOptimizerFile(d.tuneDataDir, stagedName)
	if err != nil || (staged != nil) != afterReport {
		t.Fatal("interrupted fixture lost the staging state", err)
	}
	lastID := completeOptimizerRun(t, other, "after restart")
	if lastID == firstID || lastID == crashedID {
		t.Fatal("retry reused an existing run identity")
	}
	current := readOptimizerAPI(t, d, "")
	if current.RunID != lastID || current.Best == nil || current.Best.Desc != "after restart" || current.ReportSHA256 == "" {
		t.Fatal("dashboard retained old result after recovery", current)
	}
	original := readOptimizerAPI(t, other, "?runId="+crashedID)
	if afterReport {
		var receipt optimizerRunResult
		actual, err := readOptimizerFile(d.tuneDataDir, stagedName)
		if err != nil || !bytes.Equal(staged, actual) || decodeOptimizerRun(actual, &receipt) != nil ||
			original.Interrupted || original.ReportSHA256 != receipt.ReportSHA256 || original.Best == nil || original.Best.Desc != "report awaiting publication" {
			t.Fatal("new run stranded or changed the completed report", original, err)
		}
	} else if !original.Interrupted || original.ReportSHA256 != "" || original.Best != nil {
		t.Fatal("new run made an incomplete calculation look finished", original)
	}
	for _, id := range []string{firstID, ""} {
		if _, err := other.applyOpt(id); err == nil {
			t.Fatal("proposal was not tied to the reviewed current version", id)
		}
	}
	w := httptest.NewRecorder()
	other.apiTuneOptApplyHandler(w, httptest.NewRequest(http.MethodPost, "/api/tune/opt/apply", strings.NewReader(`{"runId":"`+lastID+`"}`)))
	if w.Code != http.StatusAccepted {
		t.Fatal("reviewed proposal endpoint", w.Code, w.Body.String())
	}
	files, err := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected proposals after restart", files, err)
	}
	raw, err := os.ReadFile(files[0])
	var proposal tune.PolicyProposal
	var payload optState
	if err != nil || json.Unmarshal(raw, &proposal) != nil || json.Unmarshal(proposal.Payload, &payload) != nil || proposal.ReleaseAllowed ||
		payload.RunID != lastID || payload.ReportSHA256 != current.ReportSHA256 || payload.Best == nil || payload.Best.PnL != 24 || provider.SnapshotTable().Version != before {
		t.Fatal("proposal lost the tested version or changed the trading profile", err)
	}
}

func TestOptimizerRunHistoryKeepsCursorAcrossNewStarts(t *testing.T) {
	d := &dashboard{tuneDataDir: t.TempDir()}
	if empty := readOptimizerHistoryAPI(t, d, ""); len(empty.Runs) != 0 {
		t.Fatal("new optimizer store was not empty", empty)
	}
	when := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	writeStart := func(index int, at time.Time, version int) string {
		t.Helper()
		id := fmt.Sprintf("10000000-0000-4000-a000-%012d", index)
		raw, err := json.Marshal(optimizerRunStart{Version: version, ID: id, StartedAt: at, Days: 60, Top: 12, Configuration: defaultOptCfg()})
		if err != nil {
			t.Fatal(err)
		}
		if err := writeNewOptimizerRunFile(d.tuneDataDir, optimizerRunFile(id, "start.json"), raw); err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldest := writeStart(1, when, optimizerRunLegacyVersion)
	for i := 2; i <= 22; i++ {
		writeStart(i, when, optimizerRunVersion)
	}
	first := readOptimizerHistoryAPI(t, d, "")
	if len(first.Runs) != 20 || first.NextBefore != first.Runs[19].ID || first.Runs[0].ID <= first.Runs[19].ID {
		t.Fatal("invalid first page or unstable equal-time ordering", first)
	}
	writeStart(23, when.Add(time.Minute), optimizerRunVersion)
	second := readOptimizerHistoryAPI(t, d, "?before="+first.NextBefore)
	if len(second.Runs) != 2 || second.NextBefore != "" || second.Runs[1].ID != oldest {
		t.Fatal("new start changed the next page", second)
	}
	for _, row := range first.Runs {
		if row.ID == second.Runs[0].ID || row.ID == second.Runs[1].ID {
			t.Fatal("an earlier page was repeated", row)
		}
	}
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/runs?before=..", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatal("invalid archive cursor was accepted", w.Code)
	}
}

func TestOptimizerRunLegacyReportRemainsReadable(t *testing.T) {
	root := t.TempDir()
	id := uuid.NewString()
	cfg := defaultOptCfg()
	start, err := json.Marshal(optimizerRunStart{Version: optimizerRunLegacyVersion, ID: id, StartedAt: time.Now().UTC(), Days: 20, Top: 2, Configuration: cfg})
	if err != nil {
		t.Fatal(err)
	}
	writeNew := func(name string, raw []byte) {
		t.Helper()
		if err := writeNewOptimizerRunFile(root, name, raw); err != nil {
			t.Fatal(err)
		}
	}
	writeNew(optimizerRunHead, start)
	writeNew(optimizerRunFile(id, "start.json"), start)
	restored, err := readOptReport(root)
	if err != nil || restored == nil || !restored.Interrupted {
		t.Fatal("unfinished legacy run was lost or declared finished", restored, err)
	}
	body, err := json.Marshal(optState{RunID: id, Days: 20, Configuration: &cfg, Phase: "готово",
		Best: &optRes{Valid: true, Desc: "previous format"}})
	if err != nil {
		t.Fatal(err)
	}
	reportHash := researchstore.Hash(body)
	artifact, err := json.Marshal(optimizerRunResult{optimizerRunLegacyVersion, researchstore.Hash(start), reportHash, body})
	if err != nil {
		t.Fatal(err)
	}
	writeNew(optimizerRunFile(id, "report.json"), artifact)
	restored, err = readOptReport(root)
	if err != nil || restored == nil || restored.Interrupted || restored.ReportSHA256 != reportHash ||
		restored.Best == nil || restored.Best.Desc != "previous format" {
		t.Fatal("sealed legacy run was not readable", restored, err)
	}
	nextID := completeOptimizerRun(t, &dashboard{tuneDataDir: root}, "new format")
	archived, err := readOptimizerRunStatus(root, id)
	if err != nil || archived == nil || archived.ReportSHA256 != reportHash || nextID == id {
		t.Fatal("new run overwrote the legacy version", archived, err)
	}
}

func TestOptimizerRunBindsConfigurationAndResolvedSeed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*optState)
		valid  bool
	}{
		{"configured_seed", func(*optState) {}, true},
		{"changed_window", func(st *optState) { st.Configuration.OptDays++ }, false},
		{"changed_days", func(st *optState) { st.Days++ }, false},
		{"invented_retry", func(st *optState) { st.RetryOf = "d4eb3547-244a-4243-8ff0-2a7d064e4958" }, false},
		{"missing_configuration", func(st *optState) { st.Configuration = nil }, false},
		{"invented_seed", func(st *optState) { st.Configuration.RandomSeed = "18" }, false},
		{"recorded_clock_seed", func(st *optState) {
			st.Configuration.RandomSeed = "18"
			st.ResearchBudget = &optimizerBudgetView{SeedSource: "clock", RandomSeed: "18"}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &dashboard{tuneDataDir: t.TempDir()}
			cfg := defaultOptCfg()
			if tc.name == "configured_seed" {
				cfg.RandomSeed = "17"
			}
			job, ctx, err := d.claimOptimizerJob(20, 2, cfg)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&job.st)
			if err := job.publishTerminal(ctx, d.tuneDataDir); (err == nil) != tc.valid {
				t.Fatal("unexpected configuration acceptance", err)
			}
			recovered, err := readOptReport(d.tuneDataDir)
			if err != nil || recovered == nil || (recovered.ReportSHA256 != "") != tc.valid ||
				recovered.Interrupted == tc.valid {
				t.Fatal("wrong persistent status", recovered, err)
			}
		})
	}
}

func TestOptimizerRunStorageRejectsChangedReportAndPreservesPrior(t *testing.T) {
	d := &dashboard{tuneDataDir: t.TempDir()}
	first := completeOptimizerRun(t, d, "prior result")
	last := completeOptimizerRun(t, d, "current result")
	path, _ := optimizerPath(d.tuneDataDir, optimizerRunFile(last, "report.json"))
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"desc":"current result"`) {
		t.Fatal("completed fixture missing", err)
	}
	changed := strings.Replace(string(raw), `"desc":"current result"`, `"desc":"changed result"`, 1)
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOptReport(d.tuneDataDir); err == nil {
		t.Fatal("invalid result digest presented as current")
	}
	if _, err := d.applyOpt(last); err == nil {
		t.Fatal("modified result saved as policy proposal")
	}
	previous, err := readStoredOptimizerRun(d.tuneDataDir, first)
	if err != nil || previous.Best == nil || previous.Best.Desc != "prior result" {
		t.Fatal("damaged new artifact destroyed the older version", previous, err)
	}
	w := httptest.NewRecorder()
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state?runId="+uuid.NewString(), nil))
	if w.Code != http.StatusNotFound {
		t.Fatal("missing archive silently fell back to current", w.Code)
	}
}
