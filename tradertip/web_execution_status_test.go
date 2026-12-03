package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

type statusBroker struct {
	fakeBroker
	live bool
}

type accountStatusBroker struct{ statusBroker }

func (*accountStatusBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	panic("status must not read the broker account")
}

func (b *statusBroker) Live() bool              { return b.live }
func (*statusBroker) Balance() (float64, error) { panic("status must not read broker cash") }
func (*statusBroker) Positions() ([]broker.Position, error) {
	panic("status must not read broker positions")
}

func statusFixture() *dashboard {
	return &dashboard{br: &statusBroker{}, stocks: []Stock{{Ticker: "AFKS"}, {Ticker: "FESH"}}, eng: &Engine{manual: true,
		accountingIssues: map[string]string{"*": "adaptive financial admission requires independent review", "FESH": "uncertain broker submission private-secret", "AFKS": "imported holding without entry fees"},
		uncertainTickers: map[string]bool{"FESH": true}}}
}

func TestExecutionStatusLocalSnapshotNeverReadsBrokerOrMutatesState(t *testing.T) {
	d := statusFixture()
	codeID := strings.Repeat("a", 64)
	d.eng.decisionAudit = &engineDecisionAudit{journal: &decisionAuditJournal{codeID: codeID}}
	before, _ := json.Marshal(d.eng.accountingIssues)
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/execution/status", nil))
	var v executionStatusView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Environment != "SANDBOX" || !v.EngineAvailable || !v.Manual || !v.ReadOnly || v.ExecutionAuthorized || v.Status != "BLOCKED" || len(v.Restrictions) != 4 || v.TotalRestrictions != 4 || v.Truncated || v.SourceSHA256 != codeID {
		t.Fatal("invalid local observation", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private-secret") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("raw incident leak or cached status")
	}
	after, _ := json.Marshal(d.eng.accountingIssues)
	if string(before) != string(after) || !d.eng.uncertainTickers["FESH"] {
		t.Fatal("status changed restrictions")
	}
	if v.Restrictions[0].Scope != "*" || v.Restrictions[0].Code != "ADAPTIVE_REVIEW_REQUIRED" || v.Restrictions[1].Scope != "AFKS" {
		t.Fatal("unstable or incorrect scope labels", v.Restrictions)
	}
	if v.EntryWindow == nil || !v.EntryWindow.Open || v.EntryWindow.LastEntryMinute != 0 || v.EntryWindow.NoEntryFirstMin != 0 {
		t.Fatal("configured window snapshot unavailable", v.EntryWindow)
	}
}

func TestExecutionStatusNoImplicitAdmissionAndBoundedSafeReasons(t *testing.T) {
	for _, kind := range []string{"no_engine", "no_broker", "clear", "live", "unknown_broker", "typed_nil", "checkpoint", "many", "private_scope", "closed_window"} {
		t.Run(kind, func(t *testing.T) {
			d := &dashboard{br: &statusBroker{}, eng: &Engine{}}
			switch kind {
			case "no_engine":
				d.eng = nil
			case "no_broker":
				d.br = nil
			case "live":
				d.br = &statusBroker{live: true}
			case "unknown_broker":
				d.br = &fakeBroker{}
			case "typed_nil":
				var b *statusBroker
				d.br = b
			case "checkpoint":
				d.eng.fillCheckpoint.blocked = true
			case "many":
				d.eng.accountingIssues = map[string]string{}
				for i := 0; i < 150; i++ {
					d.eng.accountingIssues[fmt.Sprintf("T%d", i)] = "private-secret"
				}
			case "private_scope":
				d.eng.accountingIssues = map[string]string{"private-secret": "private-secret"}
			case "closed_window":
				d.eng.cfg.NoEntryFirstMin = 840
			}
			v := d.executionStatus()
			raw, _ := json.Marshal(v)
			if v.ExecutionAuthorized || !v.ReadOnly || strings.Contains(string(raw), "private-secret") {
				t.Fatal("unsafe status", string(raw))
			}
			if kind == "no_engine" && (v.EngineAvailable || v.Status != "UNAVAILABLE") {
				t.Fatal("missing engine shown ready")
			}
			if kind == "clear" && v.Status != "PRECHECK_REQUIRED" {
				t.Fatal("clear snapshot became admission")
			}
			if kind == "many" && (!v.Truncated || len(v.Restrictions) != 100 || v.TotalRestrictions != 150) {
				t.Fatal("scope silently dropped")
			}
			if kind == "private_scope" && v.Restrictions[0].Scope != "UNKNOWN" {
				t.Fatal("private scope escaped")
			}
			if kind == "closed_window" && (v.Status != "BLOCKED" || v.EntryWindow == nil || v.EntryWindow.Open || v.EntryWindow.NoEntryFirstMin != 840 || v.Restrictions[0].Code != "ENTRY_WINDOW_CLOSED") {
				t.Fatal("closed configured window advertised as clear", v)
			}
			expect := map[string]string{"live": "LIVE", "unknown_broker": "UNVERIFIED", "no_broker": "DISCONNECTED", "typed_nil": "DISCONNECTED"}
			if want := expect[kind]; want != "" && v.Environment != want {
				t.Fatal("ambiguous environment", v.Environment, want)
			}
		})
	}
}

func TestExecutionStatusReportsIndependentProfileRequiredByConfiguredExperience(t *testing.T) {
	br := &accountStatusBroker{}
	eng := &Engine{br: br, modelConfigured: true, portfolioRoot: t.TempDir(), rk: risk.New(risk.DefaultConfig())}
	d := &dashboard{br: br, eng: eng}
	now := scheduleTestDay(11, 0)
	if err := eng.checkEntryRelease(now, Action{Ticker: "FESH", IsBuy: true}); !errors.Is(err, errResearchExperienceRelease) {
		t.Fatalf("expected actual entry to require a reviewed profile: %v", err)
	}
	got := d.executionStatusAt(now)
	const hold = "INDEPENDENT_EXPERIENCE_PROFILE_REQUIRED"
	if got.EntryProfile != "unselected" || got.Status != "BLOCKED" ||
		len(got.Restrictions) != 1 || got.Restrictions[0] != (localExecutionRestriction{"*", hold}) {
		t.Fatalf("missing global entry veto: %+v", got)
	}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var orders ordersResp
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &orders) != nil ||
		orders.EntryProfile != got.EntryProfile || orders.EntryProfileHold != hold {
		t.Fatalf("orders and status disagree: %s", w.Body.String())
	}
	eng.modelConfigured = false
	if state := d.executionStatusAt(now); state.Status != "PRECHECK_REQUIRED" || state.EntryProfile != "unselected" {
		t.Fatalf("unconfigured model blocked unrelated entries: %+v", state)
	}
}

func TestExecutionStatusReportsBehaviorProfileRequiredByTicker(t *testing.T) {
	br := &accountStatusBroker{}
	eng := &Engine{br: br, portfolioRoot: t.TempDir(),
		behCovered: map[string]bool{"FESH": true, "VEON-RX": true, "MOEX": false}}
	d := &dashboard{br: br, eng: eng}
	now := time.Now()
	if err := eng.checkEntryRelease(now, Action{Ticker: "FESH", IsBuy: true}); !errors.Is(err, errResearchBehaviorRelease) {
		t.Fatalf("expected covered ticker to require a profile: %v", err)
	}
	if err := eng.checkEntryRelease(now, Action{Ticker: "MOEX", IsBuy: true}); err != nil {
		t.Fatalf("uncovered ticker inherited other instruments' hold: %v", err)
	}
	got := d.executionStatusAt(now)
	const code = "INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED"
	if got.EntryProfile != "unselected" || got.Status != "BLOCKED" ||
		got.BehaviorProfileHeld != 2 || len(got.Restrictions) != 2 ||
		got.Restrictions[0] != (localExecutionRestriction{"FESH", code}) ||
		got.Restrictions[1] != (localExecutionRestriction{"VEON-RX", code}) {
		t.Fatalf("incorrect ticker release holds: %+v", got)
	}
}

func TestExecutionStatusFilterReturnsHoldOmittedFromSummary(t *testing.T) {
	br := &accountStatusBroker{}
	e := &Engine{br: br, behCovered: map[string]bool{"YDEX": true}, accountingIssues: map[string]string{"*": "local hold"}}
	for i := 0; i < 111; i++ {
		e.behCovered[fmt.Sprintf("T%03d", i)] = true
	}
	d := &dashboard{br: br, eng: e, stocks: []Stock{{Ticker: "YDEX"}, {Ticker: "MOEX"}}}
	summary := d.executionStatus()
	if !summary.Truncated || summary.BehaviorProfileHeld != 112 {
		t.Fatal("fixture did not exercise the summary limit", summary)
	}
	for _, row := range summary.Restrictions {
		if row.Scope == "YDEX" {
			t.Fatal("fixture ticker was already visible in the summary")
		}
	}
	for ticker, expected := range map[string]int{"YDEX": 2, "MOEX": 1} {
		w := httptest.NewRecorder()
		d.apiExecutionStatusHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/status?ticker="+ticker, nil))
		var got executionStatusView
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Ticker != ticker || got.Truncated ||
			got.TotalRestrictions != expected || len(got.Restrictions) != expected || got.BehaviorProfileHeld != expected-1 ||
			got.Restrictions[0].Scope != "*" || expected == 2 && got.Restrictions[1] != (localExecutionRestriction{ticker, "INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED"}) {
			t.Fatalf("incorrect scope %s: %s", ticker, w.Body.String())
		}
	}
	for _, query := range []string{"ticker=", "ticker=UNKNOWN", "ticker=*", "ticker=MOEX&ticker=YDEX"} {
		w := httptest.NewRecorder()
		d.apiExecutionStatusHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/status?"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid ticker query accepted: %s", query)
		}
	}
}

func TestExecutionStatusFilterChecksInstrumentSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(18, 55))
	listed := scheduleTestRecord("MOEX", scheduleTestDay(18, 55))
	at := scheduleTestDay(11, 0)
	scheduleTestPublish(t, path, scheduleTestDay(10, 0), scheduleTestDay(12, 0), board, listed)
	e := configuredWindowEngine(EngineConfig{LastEntryMinute: 22 * 60})
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(at.Add(-time.Minute))
	d := &dashboard{br: e.br, eng: e}
	if got := d.executionStatusFor(at, "MOEX"); !got.EntryWindow.Open || got.TotalRestrictions != 0 {
		t.Fatalf("listed instrument unexpectedly blocked: %+v", got)
	}
	if got := d.executionStatusFor(at, "YDEX"); got.EntryWindow.Open || got.TotalRestrictions != 1 ||
		got.Restrictions[0] != (localExecutionRestriction{"YDEX", "SESSION_SCHEDULE_CLOSED"}) {
		t.Fatalf("missing instrument session not reported: %+v", got)
	}
}

func TestExecutionStatusShowsTheConfirmedEarlyOpeningInsteadOfLegacyHours(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	open, end := scheduleTestDay(7, 0), scheduleTestDay(9, 0)
	board := scheduleTestRecord("", end)
	board.Phases[0].From = open
	published := open.Add(-20 * time.Minute)
	board.KnownAt, board.PublishedAt = published, published
	scheduleTestPublish(t, path, published, open.Add(15*time.Minute), board)
	e := configuredWindowEngine(EngineConfig{NoEntryFirstMin: 5})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(published.Add(time.Minute))
	d := &dashboard{br: e.br, eng: e}

	before := d.executionStatusAt(open.Add(-time.Minute))
	if before.EntryWindow.Open || before.EntryWindow.ScheduleReason == "" || before.EntryWindow.ConfiguredReason != "" ||
		before.TotalRestrictions != 1 || before.Restrictions[0].Code != "SESSION_SCHEDULE_CLOSED" {
		t.Fatalf("preopen showed an incorrect configured opening: %+v, %+v", before.EntryWindow, before.Restrictions)
	}
	quiet := d.executionStatusAt(open.Add(4 * time.Minute))
	if quiet.EntryWindow.Open || quiet.EntryWindow.Opening != "07:00" ||
		!strings.Contains(quiet.EntryWindow.ConfiguredReason, "07:00") ||
		quiet.TotalRestrictions != 1 || quiet.Restrictions[0].Code != "ENTRY_WINDOW_CLOSED" {
		t.Fatalf("verified phase lost the actual configured pause: %+v, %+v", quiet.EntryWindow, quiet.Restrictions)
	}
	active := d.executionStatusAt(open.Add(5 * time.Minute))
	if !active.EntryWindow.Open || active.EntryWindow.ConfiguredReason != "" || active.TotalRestrictions != 0 {
		t.Fatalf("opening remained blocked after the configured pause: %+v, %+v", active.EntryWindow, active.Restrictions)
	}
}

func TestExecutionStatusExposesConfirmedEveningPhaseAfterEntryCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	end, expiry := scheduleTestDay(23, 50), scheduleTestDay(23, 40)
	board := scheduleTestRecord("", end)
	board.Phases[0].From = scheduleTestDay(19, 1)
	listed := board
	listed.Ticker = "MOEX"
	listed.Phases = append([]sessioncalendar.Phase(nil), board.Phases...)
	listed.Phases[0].From = scheduleTestDay(19, 5)
	scheduleTestPublish(t, path, scheduleTestDay(19, 10), expiry, board, listed)
	e := configuredWindowEngine(EngineConfig{LastEntryMinute: 22 * 60})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(scheduleTestDay(19, 11))
	d := &dashboard{br: e.br, eng: e}

	for _, test := range []struct {
		name, ticker string
		at           time.Time
		open, phase  bool
	}{
		{"ordinary evening", "MOEX", scheduleTestDay(20, 10), true, true},
		{"configured entry cutoff", "MOEX", scheduleTestDay(22, 5), false, true},
		{"venue entry cutoff", "MOEX", scheduleTestDay(23, 35), false, true},
		{"expired publication", "MOEX", expiry, false, false},
		{"board alone", "YDEX", scheduleTestDay(20, 10), false, false},
		{"publication not received", "MOEX", scheduleTestDay(19, 10), false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			window := d.executionStatusFor(test.at, test.ticker).EntryWindow
			if window.Open != test.open || (window.ContinuousPhase != nil) != test.phase || window.Opening != "" {
				t.Fatalf("unexpected window: %+v", window)
			}
			if phase := window.ContinuousPhase; phase != nil && (!phase.From.Equal(listed.Phases[0].From) ||
				!phase.Until.Equal(end) || !phase.ValidUntil.Equal(expiry)) {
				t.Fatalf("incorrect venue phase: %+v", phase)
			}
		})
	}
}

func TestExecutionStatusReportsKnownRiskRefusals(t *testing.T) {
	at := scheduleTestDay(11, 0)
	for _, tc := range []struct {
		name string
		code string
	}{
		{"paused risk", "RISK_ENTRY_HALTED"},
		{"blocked date", "RISK_BLACKOUT_DATE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			if tc.code == "RISK_BLACKOUT_DATE" {
				cfg.Blackouts = []string{at.Format(time.DateOnly)}
			}
			e := configuredWindowEngine(EngineConfig{})
			e.rk = risk.New(cfg)
			if tc.code == "RISK_ENTRY_HALTED" {
				e.rk.SetState(risk.State{Day: behaviorMidnight(at), DayStart: 10000, Halted: true, HaltReason: "private-test-risk-detail"})
			}
			before := e.RiskState()
			if err := e.checkEntryTime("FESH", at); err == nil {
				t.Fatal("fixture failed to refuse actual entry")
			}
			d := &dashboard{br: e.br, eng: e}
			view := d.executionStatusFor(at, "FESH")
			if view.Status != "BLOCKED" || view.ExecutionAuthorized || view.TotalRestrictions != 1 ||
				view.Restrictions[0] != (localExecutionRestriction{"*", tc.code}) {
				t.Fatalf("local status hid a known engine refusal: %+v", view)
			}
			raw, err := json.Marshal(view)
			if err != nil || strings.Contains(string(raw), "private-test-risk-detail") || e.RiskState() != before {
				t.Fatal("risk observation leaked raw details or mutated state", err)
			}
			if s := tradeSessionStatus(e, true, cycleObservation{}, at); !strings.Contains(s, "по риску") {
				t.Fatalf("order status hid the risk refusal: %s", s)
			}
			snapshot := d.riskSnapshotAt(at)
			if string(snapshot.EntryRiskCode) != tc.code || snapshot.EntryRiskReason == "" {
				t.Fatalf("risk panel hid the same refusal: %+v", snapshot)
			}
		})
	}
}

func TestRiskPanelUsesReviewedSessionCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	close := scheduleTestDay(19, 0)
	scheduleTestPublish(t, path, scheduleTestDay(10, 0), close, scheduleTestRecord("", close))
	e := configuredWindowEngine(EngineConfig{LastEntryMinute: 22*60 + 25})
	cfg := intraday.DefaultConfig()
	cfg.EntryCutoff = 20 * time.Minute
	e.iday = intraday.New(cfg)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(11, 0))
	d := &dashboard{br: e.br, eng: e}
	for _, tc := range []struct {
		at     time.Time
		text   string
		cutoff string
		open   bool
	}{
		{scheduleTestDay(18, 39), "отсечка по расписанию TQBR в 18:40:00", "18:40:00", true},
		{scheduleTestDay(18, 40), "входы закрылись в 18:40:00", "18:40:00", false},
		{scheduleTestDay(19, 1), "предыдущая публикация действовала до 05.11.2030 19:00", "", false},
	} {
		r := d.riskSnapshotAt(tc.at)
		status := d.executionStatusAt(tc.at)
		if !r.Intraday || !strings.Contains(r.IntradayNote, tc.text) || strings.Contains(r.IntradayNote, "22:25") ||
			status.EntryWindow.Open != tc.open || status.EntryWindow.EffectiveCutoff != tc.cutoff || (e.checkEntryTime("", tc.at) == nil) != tc.open {
			t.Fatalf("the risk panel and order boundary disagree at %s: %+v %+v", tc.at, r, status)
		}
	}
	e.sessionSchedule = nil
	legacy := d.executionStatusAt(scheduleTestDay(22, 26))
	if legacy.EntryWindow.Open || legacy.TotalRestrictions != 2 ||
		legacy.Restrictions[1] != (localExecutionRestriction{"*", "INTRADAY_WINDOW_CLOSED"}) {
		t.Fatalf("legacy intraday closure disappeared: %+v", legacy)
	}
}

func TestTradingPanelsUseEarlierConfiguredCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	close := scheduleTestDay(23, 50)
	scheduleTestPublish(t, path, scheduleTestDay(10, 0), close, scheduleTestRecord("", close))
	e := configuredWindowEngine(EngineConfig{LastEntryMinute: 22*60 + 25})
	cfg := intraday.DefaultConfig()
	cfg.EntryCutoff = 20 * time.Minute
	e.iday = intraday.New(cfg)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(scheduleTestDay(11, 0))
	d := &dashboard{br: e.br, eng: e}
	for _, tc := range []struct {
		name string
		at   time.Time
		open bool
	}{
		{"before cutoff", scheduleTestDay(22, 24), true},
		{"at configured cutoff", scheduleTestDay(22, 25), false},
		{"after both cutoffs", scheduleTestDay(23, 35), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := d.executionStatusAt(tc.at)
			if status.EntryWindow.Open != tc.open || status.EntryWindow.EffectiveCutoff != "22:25:00" || (e.checkEntryTime("", tc.at) == nil) != tc.open {
				t.Fatalf("entry admission at %s = %+v", tc.at, status.EntryWindow)
			}
			if note := d.riskSnapshotAt(tc.at).IntradayNote; !strings.Contains(note, "22:25") || strings.Contains(note, "23:30") {
				t.Errorf("risk panel shows %q", note)
			}
			if !tc.open {
				if text := tradeSessionStatus(e, true, cycleObservation{}, tc.at); !strings.Contains(text, "22:25") || strings.Contains(text, "23:30") {
					t.Errorf("trading status shows %q", text)
				}
			}
		})
	}
}

func TestExecutionStatusObservesQuotaWithoutRollingCounters(t *testing.T) {
	now := scheduleTestDay(11, 0)
	day := now.In(risk.MSK).Format(time.DateOnly)
	e := &Engine{cfg: EngineConfig{MaxEntriesDay: 8}, entryCountDay: day, entryCount: 8}
	d := &dashboard{eng: e}
	if got := d.executionStatusAt(now); len(got.Restrictions) != 1 || got.Restrictions[0].Code != "ENTRY_QUOTA_EXHAUSTED" {
		t.Fatalf("quota exhaustion absent: %+v", got)
	}
	if got := d.executionStatusAt(now.AddDate(0, 0, 1)); got.TotalRestrictions != 0 || e.entryCountDay != day || e.entryCount != 8 {
		t.Fatalf("stale quota applied or counter reset: %+v", got)
	}
	if got := d.executionStatusAt(now.AddDate(0, 0, -1)); len(got.Restrictions) != 1 || got.Restrictions[0].Code != "ENTRY_QUOTA_HISTORY_UNKNOWN" {
		t.Fatalf("clock rollback did not trigger hold: %+v", got)
	}
}

func TestExecutionStatusRejectsWritesAndCancelledRequests(t *testing.T) {
	d := statusFixture()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		w := httptest.NewRecorder()
		d.apiExecutionStatusHandler(w, httptest.NewRequest(method, "/api/execution/status", nil))
		if w.Code != 405 || w.Header().Get("Allow") != "GET" {
			t.Fatal("write method accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	d.apiExecutionStatusHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/status", nil).WithContext(ctx))
	if w.Code != http.StatusRequestTimeout {
		t.Fatal("cancelled observation accepted")
	}
}

func TestExecutionStatusBrowser(t *testing.T) {
	driver, node, out := os.Getenv("TRADERTIP_EXECUTION_DRIVER"), os.Getenv("TRADERTIP_EXECUTION_NODE"), os.Getenv("TRADERTIP_EXECUTION_OUTPUT")
	if driver == "" || node == "" || out == "" {
		t.Skip("isolated browser tools are required")
	}
	d := statusFixture()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/research":
			d.researchPageHandler(w, r)
		case "/assets/research.js", "/assets/research.css":
			raw, err := assetsFS.ReadFile("webui" + r.URL.Path)
			if err != nil {
				http.Error(w, "static unavailable", 500)
				return
			}
			if strings.HasSuffix(r.URL.Path, ".js") {
				w.Header().Set("Content-Type", "text/javascript")
			} else {
				w.Header().Set("Content-Type", "text/css")
			}
			w.Write(raw)
		case "/api/execution/status":
			if r.URL.Query().Get("case") == "outage" {
				http.Error(w, "unavailable", 503)
				return
			}
			fixture := statusFixture()
			switch r.URL.Query().Get("case") {
			case "clear":
				fixture.eng.accountingIssues = nil
				fixture.eng.uncertainTickers = nil
			case "none":
				fixture.eng = nil
			case "live":
				fixture.br = &statusBroker{live: true}
			case "schedule":
				fixture.eng.sessionSchedule = newRuntimeSessionSchedule("")
			case "risk", "blackout":
				fixture.eng.accountingIssues = nil
				fixture.eng.uncertainTickers = nil
				cfg := risk.DefaultConfig()
				cfg.TradeOnGap = true
				if r.URL.Query().Get("case") == "blackout" {
					cfg.Blackouts = []string{time.Now().In(risk.MSK).Format(time.DateOnly)}
				}
				fixture.eng.rk = risk.New(cfg)
				if r.URL.Query().Get("case") == "risk" {
					fixture.eng.rk.SetState(risk.State{Halted: true, HaltReason: "private-test-risk-detail"})
				}
			case "window":
				fixture.eng.cfg.LastEntryMinute = 1080
				fixture.eng.cfg.NoEntryFirstMin = 840
			case "cooldown", "cooldown_unknown":
				fixture.eng.cfg.Cooldown = 10 * time.Minute
				fixture.eng.lastTrade = map[string]time.Time{"FESH": time.Now()}
				if r.URL.Query().Get("case") == "cooldown_unknown" {
					fixture.eng.lastTrade["FESH"] = time.Time{}
				}
			case "cooldown_invalid":
				fixture.eng.cfg.Cooldown = -time.Minute
			}
			fixture.apiExecutionStatusHandler(w, r)
		default:
			http.Error(w, "isolated unavailable", 503)
		}
	})
	server := httptest.NewServer(h)
	defer server.Close()
	ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, out)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, raw)
	}
	if _, err := os.Stat(filepath.Join(out, "result.json")); err != nil {
		t.Fatal("browser proof missing", err)
	}
}
