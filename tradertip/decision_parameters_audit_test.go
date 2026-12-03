package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func parameterAuditCycleFixture(t *testing.T, policy bool) (*Engine, []byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	e.cfg.MaxShare, e.cfg.MinEntryScore = .2, .6
	if policy {
		e.SetParamProvider(profileProvider(t, true, false))
	}
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	if br.buys+br.sells != 0 {
		t.Fatal("HOLD audit fixture changed exposure")
	}
	read := func(name string) []byte {
		raw, err := os.ReadFile(filepath.Join(dir, "audit", name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	return e, read("events.jsonl"), read("parameter-profiles.jsonl")
}

func TestParameterAuditActualCycleBindsParametersAndFrozenTuning(t *testing.T) {
	for _, policy := range []bool{false, true} {
		e, events, profiles := parameterAuditCycleFixture(t, policy)
		result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
		if err != nil || len(result.Bindings) != 1 || result.Bindings[0].Binding.ParametersVerified != 138 || (result.Bindings[0].Binding.PolicyID != "") != policy || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
			t.Fatal("actual cycle evidence not linked", err, result)
		}
		e.cfg.MaxShare = .01 // detached evidence must retain the original .2
		again, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
		if err != nil || !reflect.DeepEqual(result, again) {
			t.Fatal("later engine configuration changed the captured episode", err)
		}
		if root := os.Getenv("TRADERTIP_PARAMETER_AUDIT_EXPORT"); root != "" && policy {
			if err = os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(result)
			for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": raw} {
				if err = os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestParameterAuditReviewedOpeningKeepsConfiguredDelay(t *testing.T) {
	dir := t.TempDir()
	auditDir := filepath.Join(dir, "audit")
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, "", br, nil)
	e.cfg.MaxShare, e.cfg.NoEntryFirstMin = .2, 5
	open, close := scheduleTestDay(7, 0), scheduleTestDay(9, 0)
	board := scheduleTestRecord("", close)
	board.KnownAt, board.PublishedAt = open.Add(-time.Minute), open.Add(-time.Minute)
	board.Phases[0].From = open
	path := filepath.Join(dir, "schedule.json")
	scheduleTestPublish(t, path, open, close, board)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(open.Add(time.Minute))
	if err := configureDecisionAudit(e, auditDir, decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	for _, minutes := range []int{4, 5} {
		a := decisionTestArguments()
		a.At, a.Config = open.Add(time.Duration(minutes)*time.Minute), e.cfg
		a.Hurdle = math.Max(1.001, 1+2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct))
		clock := e.sessionDecision("", a.At)
		if !validReviewedDecisionOpening(clock) {
			t.Fatal("scheduled opening was not captured", clock)
		}
		a.ReviewedSession = &clock
		acts, cycle := e.decisionAudit.decide(a, br.Lot, productionDecisionDependencies(e.cfg), nil)
		cycle.end()
		if len(acts) != minutes-4 {
			t.Fatalf("unexpected decisions %d minutes after opening: %+v", minutes, acts)
		}
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(auditDir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(auditDir, "parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	verified, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
	if err != nil || len(verified.Bindings) != 2 || verified.ExecutionAuthorized {
		t.Fatalf("audited opening did not retain its configured pause: %+v, %v", verified, err)
	}
	rows, err := readDecisionAudit(bytes.NewReader(events), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Stage != "decision" {
			continue
		}
		env := row.Envelope
		if string(env.Input.Config["NoEntryFirstMin"]) != "5" || env.Input.ReviewedSession == nil ||
			!env.Input.ReviewedSession.ReviewedOpen.Equal(open) {
			t.Fatal("configured pause and the confirmed opening were not kept separately")
		}
		env.Input.ReviewedSession.ValidUntil = env.Input.At
		raw := decisionTestEncode(t, env, true)
		if _, err := replayDecisionEnvelope(raw, decisionParametersCode()); err == nil {
			t.Fatal("replay accepted an expired reviewed opening")
		}
	}
}

func TestParameterAuditRetainsProactivePlanBeforeDecision(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		name := "checks a consumed plan"
		if blocked {
			name = "checks a plan the original rules never requested"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
			e := recoveryEngine(t, "", br, nil)
			at := proactiveRuntimeAt()
			controller := proactiveRuntimeController(t, at)
			e.cfg = EngineConfig{Proactive: controller, MaxShare: .2, AvoidSideways: blocked, StepMins: 5}
			if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
				t.Fatal(err)
			}
			before, err := controller.TrySnapshotRuntime()
			if err != nil {
				t.Fatal(err)
			}
			args := decisionTestArguments()
			args.At, args.Config = at, e.cfg
			args.Quotes[0].Regime = "боковик"
			args.Hurdle = math.Max(1.001, 1+2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct))
			actions, cycle := e.decisionAudit.decide(args, func(string) int { return 1 }, productionDecisionDependencies(e.cfg), nil)
			if (!blocked && len(actions) != 1) || (blocked && len(actions) != 0) {
				t.Fatal("unexpected original strategy decisions", actions)
			}
			cycle.stage("after_rebalance", actions)
			cycle.stage("execution_candidates", actions)
			for i, action := range actions {
				cycle.action(i, action, "risk_entry_denied")
			}
			cycle.end()
			if err := e.closeDecisionAudit(); err != nil {
				t.Fatal(err)
			}
			read := func(name string) []byte {
				t.Helper()
				raw, err := os.ReadFile(filepath.Join(dir, "audit", name))
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			events, profiles := read("events.jsonl"), read("parameter-profiles.jsonl")
			verified, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
			if err != nil || len(verified.Bindings) != 1 {
				t.Fatal("normal audit verifier rejected the episode", err, verified)
			}
			plan := verified.Bindings[0].Binding.ProactiveBefore
			if plan == nil || plan.SnapshotID != before.ID() || (plan.CallsVerified == 0) != blocked || verified.ExecutionAuthorized {
				t.Fatal("lost the original plan or confused recorded and uncalled requests", plan)
			}
			if root := os.Getenv("TRADERTIP_PARAMETER_AUDIT_EXPORT"); root != "" {
				sample := "proactive-consumed"
				if blocked {
					sample = "proactive-uncalled"
				}
				folder := filepath.Join(root, sample)
				if err := os.Mkdir(folder, 0700); err != nil {
					t.Fatal(err)
				}
				for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles} {
					if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}

			var row decisionParameterAuditRecord
			if err := json.Unmarshal(profiles, &row); err != nil {
				t.Fatal(err)
			}
			records, err := readDecisionAudit(bytes.NewReader(events), 2<<20)
			if err != nil {
				t.Fatal(err)
			}
			var original *decisionEnvelope
			for _, record := range records {
				if record.Stage == "decision" {
					original = record.Envelope
					break
				}
			}
			if original == nil {
				t.Fatal("original decision missing")
			}
			if !blocked {
				other, issue := captureDecisionProactiveBefore(proactive.NewIsolated(controller.Config()), at)
				if len(other) == 0 || issue != "" {
					t.Fatal("same-configuration control snapshot could not be constructed")
				}
				row.ProactiveBeforeGzip = other
				if _, err := verifyDecisionProactiveBefore(row, decisionTestEncode(t, original, false), original, decisionParametersCode()); err == nil {
					t.Fatal("audit accepted a substituted plan with different answers")
				}
				return
			}
			snapshot, err := readDecisionProactiveBefore(row.ProactiveBeforeGzip)
			if err != nil || snapshot == nil {
				t.Fatal("recorded plan unavailable for replay", err)
			}
			compressed, err := base64.StdEncoding.DecodeString(row.ProactiveBeforeGzip)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readDecisionProactiveBefore(base64.StdEncoding.EncodeToString(append(compressed, 0))); err == nil {
				t.Fatal("snapshot decoder accepted trailing data")
			}
			isolated, err := snapshot.Restore()
			if err != nil {
				t.Fatal(err)
			}
			variant, err := original.Input.restore()
			if err != nil {
				t.Fatal(err)
			}
			variant.Config.AvoidSideways = false
			replayed, err := captureDecisionEnvelope(variant, decisionParametersCode(), decisionDependencies{Proactive: isolated}, nil)
			if err != nil || len(replayed.Output.Actions) != 1 || replayed.Output.Actions[0].ProactBranch == "" {
				t.Fatal("restored plan could not evaluate the new request", err)
			}
			after, err := controller.TrySnapshotRuntime()
			if err != nil || after.ID() != before.ID() {
				t.Fatal("offline replay changed the original plan", err)
			}
		})
	}
}

func TestParameterAuditActualCycleProposalHasTheSameParameterEpisode(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	e.cfg.MaxShare = .2
	e.SetManual(true)
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if len(e.PendingOrders()) != 1 || br.buys+br.sells != 0 {
		t.Fatal("actual audited BUY cycle did not produce one manual proposal", e.CycleObservation(), e.Rejections())
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	profiles, _ := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
	if err != nil || len(result.Bindings) != 1 {
		t.Fatal("proposal episode failed parameter verification", err)
	}
}

func TestParameterAuditMultipleCyclesRetainTheirOwnConfiguration(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, "", br, nil)
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	for _, share := range []float64{.2, .1} {
		e.cfg.MaxShare = share
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	profiles, _ := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
	if err != nil || len(result.Bindings) != 2 || result.Bindings[0].Cycle == result.Bindings[1].Cycle || result.Bindings[0].Binding.ConfigurationID == result.Bindings[1].Binding.ConfigurationID {
		t.Fatal("cycles lost their individual configuration", err, result)
	}
	lines := bytes.SplitAfter(profiles, []byte("\n"))
	if _, err := verifyDecisionParameterAudit(events, lines[0], decisionParametersCode(), 2<<20); err == nil {
		t.Fatal("missing second profile accepted")
	}
}

func TestParameterAuditEmptySessionIsNotEvidence(t *testing.T) {
	j, file := testDecisionJournal(t)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(file)
	if _, err := verifyDecisionParameterAudit(events, nil, decisionTestCode, 2<<20); err == nil {
		t.Fatal("session without observed cycles passed")
	}
}

func TestParameterAuditRejectsMissingForeignAndRehashedProfiles(t *testing.T) {
	_, events, profiles := parameterAuditCycleFixture(t, false)
	var original decisionParameterAuditRecord
	if err := json.Unmarshal(bytes.TrimSpace(profiles), &original); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing", "truncated", "duplicate", "cycle", "code", "time", "decision", "profile", "foreign-parameters"} {
		t.Run(kind, func(t *testing.T) {
			row := original
			var changed []byte
			switch kind {
			case "missing":
				changed = nil
			case "truncated":
				changed = profiles[:len(profiles)-1]
			case "duplicate":
				changed = append(append([]byte(nil), profiles...), profiles...)
			case "cycle":
				row.Cycle += "1"
			case "code":
				row.CodeID = strings.Repeat("f", 64)
			case "time":
				row.At = row.At.Add(time.Second)
			case "decision":
				row.DecisionDigest = strings.Repeat("f", 64)
			case "profile":
				row.ProfileID = strings.Repeat("f", 64)
			case "foreign-parameters":
				row.Profile = string(decisionParametersChangeConfiguration(t, []byte(row.Profile), func(cfg map[string]json.RawMessage) {
					var engine map[string]json.RawMessage
					_ = json.Unmarshal(cfg["engine"], &engine)
					engine["MaxShare"] = json.RawMessage("0.9")
					cfg["engine"], _ = json.Marshal(engine)
				}))
				row.ProfileID = researchstore.Hash([]byte(row.Profile))
			}
			if changed == nil && kind != "missing" {
				row.Digest, _ = parameterAuditDigest(row)
				changed, _ = json.Marshal(row)
				changed = append(changed, '\n')
			}
			if result, err := verifyDecisionParameterAudit(events, changed, decisionParametersCode(), 2<<20); err == nil || result.Status != "" {
				t.Fatal("foreign/incomplete evidence produced a verified result", kind)
			}
		})
	}
	if _, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), int64(len(events)+len(profiles)-1)); err == nil {
		t.Fatal("shared reader budget ignored")
	}
	if _, err := verifyDecisionParameterAudit(events[:len(events)-1], profiles, decisionParametersCode(), 2<<20); err == nil {
		t.Fatal("unsealed audit accepted")
	}
}

func TestParameterAuditUnavailableCapturePreservesOriginalDecision(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{}
	e := recoveryEngine(t, "", br, nil)
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	e.decisionAudit.parameters = func(tune.ParamProvider) (*executionprofile.Snapshot, error) {
		return nil, errors.New("PRIVATE_CAPTURE_ERROR")
	}
	a := decisionTestArguments()
	acts, cycle := e.decisionAudit.decide(a, br.Lot, productionDecisionDependencies(a.Config), nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 20 {
		t.Fatal("observer changed original decision", acts)
	}
	cycle.end()
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	profiles, _ := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	if _, err := readDecisionAudit(bytes.NewReader(events), 2<<20); err != nil {
		t.Fatal("parameter unavailability changed existing event contract", err)
	}
	if bytes.Contains(profiles, []byte("PRIVATE_CAPTURE_ERROR")) || !bytes.Contains(profiles, []byte("parameter_capture_unavailable")) {
		t.Fatal("unavailability lost or private error exposed")
	}
	if _, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20); err == nil {
		t.Fatal("unavailable parameter capture passed")
	}
}

type parameterCloseFailure struct{ bytes.Buffer }

func (*parameterCloseFailure) Close() error { return errors.New("private close failure") }

type parameterDiskFault struct {
	*os.File
	fault string
}

func (f *parameterDiskFault) Write(p []byte) (int, error) {
	switch f.fault {
	case "full":
		return 0, &os.PathError{Op: "write", Path: "fixture", Err: syscall.ENOSPC}
	case "partial":
		n, err := f.File.Write(p[:1])
		if err != nil {
			return n, err
		}
		return n, syscall.ENOSPC
	}
	return f.File.Write(p)
}

func (f *parameterDiskFault) Sync() error {
	if f.fault == "sync" {
		return syscall.ENOSPC
	}
	return f.File.Sync()
}

func TestParameterAuditResumesAfterDiskFullAndRetainsGap(t *testing.T) {
	br := &decisionSandboxBroker{}
	e := recoveryEngine(t, "", br, nil)
	folder := filepath.Join(t.TempDir(), "audit")
	if err := configureDecisionAudit(e, folder, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	j := e.decisionAudit.journal
	t.Cleanup(func() { _ = j.Close() })
	disk := &parameterDiskFault{File: j.parameterFile.(*os.File)}
	j.parameterFile = disk
	run := func(wantCapture bool) (time.Time, string) {
		t.Helper()
		args := decisionTestArguments()
		args.At = time.Now().UTC()
		acts, cycle := e.decisionAudit.decide(args, br.Lot, productionDecisionDependencies(args.Config), nil)
		if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 20 || cycle.captured != wantCapture {
			t.Fatalf("cycle changed the decision or used invalid evidence: %+v, captured %t", acts, cycle.captured)
		}
		cycle.stage("after_rebalance", acts)
		cycle.stage("execution_candidates", nil)
		cycle.end()
		return args.At, cycle.id
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	checkAPI := func(state string, missed uint64) {
		t.Helper()
		w := httptest.NewRecorder()
		(&dashboard{eng: e, br: br}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
		var response ordersResp
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK ||
			response.DecisionAudit == nil || *response.DecisionAudit != (decisionAuditStatus{State: state, MissedCycles: missed}) {
			t.Fatalf("orders response lost audit status: %d, %+v, %v", w.Code, response.DecisionAudit, err)
		}
	}
	_, original := run(true)
	prefix, profiles := read("events.jsonl"), read("parameter-profiles.jsonl")
	checkAPI("recording", 0)

	disk.fault = "full"
	first, _ := run(false)
	last, _ := run(false)
	if !bytes.Equal(prefix, read("events.jsonl")) || !bytes.Equal(profiles, read("parameter-profiles.jsonl")) {
		t.Fatal("zero-byte failure changed the committed prefix")
	}
	checkAPI("disk_full", 2)

	disk.fault = ""
	resumedAt, resumed := run(true)
	checkAPI("recording_with_gap", 2)
	events := read("events.jsonl")
	if !bytes.HasPrefix(events, prefix) {
		t.Fatal("resuming changed a prior journal record")
	}
	var resumedRecords []decisionAuditRecord
	for _, encoded := range bytes.Split(bytes.TrimSuffix(events[len(prefix):], []byte{'\n'}), []byte{'\n'}) {
		var row decisionAuditRecord
		if err := json.Unmarshal(encoded, &row); err != nil {
			t.Fatal(err)
		}
		resumedRecords = append(resumedRecords, row)
	}
	if len(resumedRecords) != 5 {
		t.Fatalf("expected a gap plus the next complete cycle, got %d records", len(resumedRecords))
	}
	gap := resumedRecords[0]
	if gap.Stage != "recording_gap" || gap.RecordingGap == nil || gap.RecordingGap.Cycles != 2 ||
		!gap.RecordingGap.FirstAt.Equal(first) || !gap.RecordingGap.LastAt.Equal(last) || !gap.At.Equal(resumedAt) ||
		resumedRecords[1].Stage != "decision" || resumedRecords[1].Cycle != resumed ||
		resumedRecords[1].Previous != gap.Digest || resumedRecords[4].Stage != "cycle_end" {
		t.Fatalf("the missing interval or next cycle was not recorded: %+v", gap)
	}
	rows := bytes.Split(bytes.TrimSuffix(read("parameter-profiles.jsonl"), []byte{'\n'}), []byte{'\n'})
	if len(rows) != 2 {
		t.Fatalf("expected two committed parameter profiles, got %d", len(rows))
	}
	var before, after decisionParameterAuditRecord
	if json.Unmarshal(rows[0], &before) != nil || json.Unmarshal(rows[1], &after) != nil ||
		before.Cycle != original || after.Cycle != resumed || after.Sequence != before.Sequence+1 || after.Previous != before.Digest {
		t.Fatal("resuming broke the parameter sequence")
	}
	if err := j.Close(); err == nil || !strings.Contains(err.Error(), "recording gap") {
		t.Fatal("a journal with missing cycles was sealed", err)
	}
	if _, err := readDecisionAudit(bytes.NewReader(read("events.jsonl")), 8<<20); err == nil ||
		!strings.Contains(err.Error(), "recording gap") {
		t.Fatal("the offline reader accepted incomplete evidence", err)
	}
	if out := os.Getenv("TRADERTIP_DECISION_GAP_EXPORT"); out != "" {
		for _, name := range []string{"events.jsonl", "parameter-profiles.jsonl"} {
			if err := os.WriteFile(filepath.Join(out, name), read(name), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestParameterAuditCannotResumeAfterPartialStorageFailure(t *testing.T) {
	for _, fault := range []string{"partial", "sync"} {
		t.Run(fault, func(t *testing.T) {
			j, path := testDecisionJournal(t)
			disk := &parameterDiskFault{File: j.parameterFile.(*os.File), fault: fault}
			j.parameterFile = disk
			if j.writeParameterProfile(j.cycleID(), time.Now(), nil, nil) == nil {
				t.Fatal("failed parameter append appeared successful")
			}
			disk.fault = ""
			if j.writeParameterProfile(j.cycleID(), time.Now(), nil, nil) == nil {
				t.Fatal("wrote past an unverified journal tail")
			}
			if j.recordingStatus().State != "unavailable" || j.Close() == nil {
				t.Fatal("failure was advertised as recoverable")
			}
			raw, err := os.ReadFile(path)
			if err != nil || bytes.Contains(raw, []byte("session_end")) || bytes.Contains(raw, []byte("recording_gap")) {
				t.Fatalf("journal contains a recovery marker after a damaged append: %v", err)
			}
		})
	}
}

func TestParameterAuditWriteBudgetAndCloseFailureCannotSeal(t *testing.T) {
	for _, kind := range []string{"write", "budget", "close"} {
		t.Run(kind, func(t *testing.T) {
			j, file := testDecisionJournal(t)
			if err := j.parameterFile.Close(); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "write":
				j.parameterFile = &decisionFailFile{fail: true}
			case "budget":
				j.parameterFile = &decisionFailFile{}
				j.limit = j.used
			case "close":
				j.parameterFile = &parameterCloseFailure{}
			}
			if kind != "close" && j.writeParameterProfile(j.cycleID(), time.Now(), nil, nil) == nil {
				t.Fatal("write or shared budget failure ignored")
			}
			if err := j.Close(); err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal("failed sidecar sealed or private detail leaked", err)
			}
			raw, _ := os.ReadFile(file)
			if _, err := readDecisionAudit(bytes.NewReader(raw), 2<<20); err == nil {
				t.Fatal("event stream sealed after parameter storage failure")
			}
		})
	}
}

func TestParameterAuditCLIExactPinsAndNoTradingFlags(t *testing.T) {
	_, events, profiles := parameterAuditCycleFixture(t, false)
	dir := t.TempDir()
	aPath, pPath := filepath.Join(dir, "events.jsonl"), filepath.Join(dir, "profiles.jsonl")
	if err := os.WriteFile(aPath, events, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pPath, profiles, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--audit", aPath, "--expected-audit-sha256", researchstore.Hash(events), "--profiles", pPath, "--expected-profiles-sha256", researchstore.Hash(profiles), "--code-sha256", decisionParametersCode()}
	var out, stderr bytes.Buffer
	if err := runDecisionParameterAuditCheck(args, &out, &stderr); err != nil || out.Len() == 0 {
		t.Fatal(err)
	}
	wrong := append([]string(nil), args...)
	wrong[7] = strings.Repeat("f", 64)
	for _, bad := range [][]string{nil, wrong, append(append([]string(nil), args...), "--trade"), {"--live"}, {"--sandbox"}} {
		out.Reset()
		if err := runDecisionParameterAuditCheck(bad, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid command emitted a verified audit")
		}
	}
}
