package main

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

const scheduledPolicySchema = "sandbox-rejected-policy-scheduled-v1"

var policyLaunchName = regexp.MustCompile(`^session-[a-zA-Z0-9_-]{1,80}$`)

type scheduledPolicyRule struct {
	Filter       string  `json:"filter"`
	Veto         string  `json:"veto,omitempty"`
	MinimumScore *string `json:"minimumScore"`
}

func (r scheduledPolicyRule) validVeto() bool {
	if r.Veto == "" {
		return true // older registered trials used the filter family
	}
	switch r.Filter {
	case "режим":
		return r.Veto == "hard-sideways" || r.Veto == "range-score"
	case "min-score":
		return r.Veto == "min-score" || r.Veto == "pilot-score"
	default:
		return r.Veto == r.Filter
	}
}

type scheduledPolicyDevelopmentEvidence struct {
	ConfirmedOrders   int  `json:"confirmedOrders"`
	MaxClosed         int  `json:"maxClosed"`
	RequiredClosures  int  `json:"requiredClosures"`
	UnverifiedReplays *int `json:"unverifiedReplays,omitempty"`
}

type scheduledPolicyMode struct {
	Mode        string   `json:"mode"`
	Entries     int      `json:"entries"`
	Closed      int      `json:"closed"`
	NetRub      *float64 `json:"netRub"`
	DrawdownPct float64  `json:"drawdownPct"`
}

type sampledCostScenario struct {
	scheduledPolicyMode
	RealizedNetRub float64              `json:"realizedNetRub"`
	PartialExits   *sampledPartialExits `json:"partialExits,omitempty"`
}

type sampledPartialExits struct {
	Positions int     `json:"positions"`
	Shares    int     `json:"shares"`
	NetRub    float64 `json:"netRub"`
}

type sampledCostView struct {
	QuotePairs int                   `json:"quotePairs"`
	From       string                `json:"fromDateMSK"`
	Through    string                `json:"throughDateMSK"`
	Scenarios  []sampledCostScenario `json:"scenarios"`
}

type sampledCostReport struct {
	QuotePairs int    `json:"quotePairs"`
	From       string `json:"fromDateMSK"`
	Through    string `json:"throughDateMSK"`
	Scenarios  map[string]struct {
		Entries      int     `json:"entries"`
		Closed       int     `json:"closed"`
		Realized     string  `json:"realizedNetRub"`
		Net          *string `json:"fullyClosedNetRub"`
		Drawdown     string  `json:"sampledDrawdownPct"`
		PartialExits *struct {
			Positions int    `json:"positions"`
			Shares    int    `json:"shares"`
			NetRub    string `json:"netRub"`
		} `json:"partialExits"`
	} `json:"scenarios"`
}

func (p sampledCostReport) projection(pairs map[string]int, total int) (*sampledCostView, bool) {
	if p.QuotePairs != total || total <= 0 || len(p.Scenarios) != 2 || pairs[p.From] == 0 || pairs[p.Through] == 0 || p.From > p.Through {
		return nil, false
	}
	for day := range pairs {
		if day < p.From || day > p.Through {
			return nil, false
		}
	}
	view := &sampledCostView{QuotePairs: total, From: p.From, Through: p.Through}
	for _, key := range []string{"observed", "double_fee_and_slippage"} {
		s, ok := p.Scenarios[key]
		drawdown, drawdownErr := strconv.ParseFloat(s.Drawdown, 64)
		realized, realizedErr := strconv.ParseFloat(s.Realized, 64)
		if !ok || drawdownErr != nil || realizedErr != nil || !fillNumber(drawdown) || drawdown < 0 || drawdown > 100 ||
			!fillNumber(realized) || s.Closed < 0 || s.Entries < s.Closed || s.Entries > total ||
			(s.Net != nil) != (s.Closed == s.Entries) || s.Closed == 0 && realized != 0 {
			return nil, false
		}
		scenario := sampledCostScenario{scheduledPolicyMode: scheduledPolicyMode{
			Mode: key, Entries: s.Entries, Closed: s.Closed, DrawdownPct: drawdown,
		}, RealizedNetRub: realized}
		if s.Net != nil {
			net, err := strconv.ParseFloat(*s.Net, 64)
			if err != nil || net != realized {
				return nil, false
			}
			scenario.NetRub = &net
		}
		if partial := s.PartialExits; partial != nil {
			net, err := strconv.ParseFloat(partial.NetRub, 64)
			if err != nil || !fillNumber(net) || partial.Positions < 0 || partial.Positions > s.Entries-s.Closed ||
				partial.Shares < partial.Positions || partial.Positions == 0 && (partial.Shares != 0 || net != 0) {
				return nil, false
			}
			scenario.PartialExits = &sampledPartialExits{Positions: partial.Positions, Shares: partial.Shares, NetRub: net}
		}
		view.Scenarios = append(view.Scenarios, scenario)
	}
	return view, true
}

type scheduledPolicyFilterCounts struct {
	Observations int `json:"observations"`
	Positive     int `json:"positive"`
	Negative     int `json:"negative"`
	Flat         int `json:"flat"`
	NoEntry      int `json:"noEntry"`
	Unresolved   int `json:"unresolved"`
}

type scheduledPolicyFilterView struct {
	scheduledPolicyFilterCounts
	Filter  string  `json:"filter"`
	GainRub float64 `json:"gainRub"`
	LossRub float64 `json:"lossRub"`
}

type scheduledPolicySidewaysReplay struct {
	Observations int            `json:"observations"`
	Excluded     int            `json:"excluded"`
	NextFilters  map[string]int `json:"excludedByNextFilter"`
}

type scheduledPolicyReplayCoverage struct {
	BuyDecisions int `json:"buyDecisions"`
	OtherBlocks  int `json:"otherBlocks"`
	Unverified   int `json:"unverified"`
}

type scheduledPolicyDecision struct {
	ID             string               `json:"id"`
	Ticker         string               `json:"ticker"`
	Filter         string               `json:"filter"`
	At             time.Time            `json:"at"`
	Status         string               `json:"status"`
	OriginalReason string               `json:"originalReason,omitempty"`
	Reason         string               `json:"reason,omitempty"`
	Shares         int                  `json:"shares,omitempty"`
	NetRub         *float64             `json:"netRub,omitempty"`
	PartialExit    *sampledPositionExit `json:"partialExit,omitempty"`
	BookModel      *sampledBookModel    `json:"bookModel,omitempty"`
}

type sampledBookModel struct {
	Status      string               `json:"status"`
	Reason      string               `json:"reason,omitempty"`
	Shares      int                  `json:"shares,omitempty"`
	NetRub      *float64             `json:"netRub,omitempty"`
	PartialExit *sampledPositionExit `json:"partialExit,omitempty"`
}

type sampledPositionExit struct {
	SoldShares      int      `json:"soldShares"`
	RemainingShares int      `json:"remainingShares"`
	EntryDebitRub   float64  `json:"entryDebitRub"`
	ExitCreditRub   float64  `json:"exitCreditRub"`
	NetRub          *float64 `json:"netRub"`
}

func (p *sampledPositionExit) valid(reason string) bool {
	return p == nil || reason == "exit_depth_insufficient" &&
		p.SoldShares > 0 && p.RemainingShares > 0 && p.EntryDebitRub > 0 && p.ExitCreditRub > 0 &&
		fillNumber(p.EntryDebitRub) && fillNumber(p.ExitCreditRub) && p.NetRub != nil &&
		sameFillAmount(*p.NetRub, p.ExitCreditRub-p.EntryDebitRub)
}

func (m sampledBookModel) valid() bool {
	if m.PartialExit != nil && (m.Status != "unresolved" || !m.PartialExit.valid(m.Reason)) {
		return false
	}
	switch m.Status {
	case "closed":
		return m.Reason == "" && m.Shares > 0 && m.NetRub != nil && fillNumber(*m.NetRub)
	case "no_fill":
		return m.Shares == 0 && m.NetRub == nil && (m.Reason == "ask_above_limit" || m.Reason == "below_minimum")
	case "unresolved":
		return m.Shares == 0 && m.NetRub == nil && (m.Reason == "entry_book_unavailable" ||
			m.Reason == "exit_book_unavailable" || m.Reason == "exit_depth_insufficient")
	default:
		return false
	}
}

const scheduledPolicyPageSize = 12

type scheduledPolicyPageQuery struct {
	day    string
	ticker string
	offset int
}

type scheduledPolicyDecisionSummary struct {
	Counts  map[string]int `json:"counts"`
	GainRub float64        `json:"gainRub"`
	LossRub float64        `json:"lossRub"`
}

type scheduledPolicyDecisionPage struct {
	Day     string                         `json:"day"`
	Ticker  string                         `json:"ticker"`
	Offset  int                            `json:"offset"`
	Limit   int                            `json:"limit"`
	Total   int                            `json:"total"`
	Days    []string                       `json:"days"`
	Tickers []string                       `json:"tickers"`
	Summary scheduledPolicyDecisionSummary `json:"summary"`
}

type scheduledPolicyDecisionOutcomes struct {
	Counts    map[string]int               `json:"counts"`
	GainRub   float64                      `json:"gainRub"`
	LossRub   float64                      `json:"lossRub"`
	Decisions []scheduledPolicyDecision    `json:"decisions"`
	Page      *scheduledPolicyDecisionPage `json:"page,omitempty"`
}

func (o scheduledPolicyDecisionOutcomes) page(query scheduledPolicyPageQuery) *scheduledPolicyDecisionOutcomes {
	days, tickers := make([]string, 0), make([]string, 0)
	seenDays, seenTickers := make(map[string]bool), make(map[string]bool)
	matching := make([]scheduledPolicyDecision, 0)
	summary := scheduledPolicyDecisionSummary{Counts: make(map[string]int, len(o.Counts))}
	for status := range o.Counts {
		summary.Counts[status] = 0
	}
	for _, row := range o.Decisions {
		day := decisionAuditDate(row.At)
		if !seenDays[day] {
			days = append(days, day)
			seenDays[day] = true
		}
		if query.day != "" && day != query.day {
			continue
		}
		if !seenTickers[row.Ticker] {
			tickers = append(tickers, row.Ticker)
			seenTickers[row.Ticker] = true
		}
		if query.ticker != "" && query.ticker != row.Ticker {
			continue
		}
		matching = append(matching, row)
		summary.Counts[row.Status]++
		if row.NetRub != nil {
			summary.GainRub += max(*row.NetRub, 0)
			summary.LossRub += max(-*row.NetRub, 0)
		}
	}
	slices.Sort(tickers)
	offset := min(query.offset, max(0, (len(matching)-1)/scheduledPolicyPageSize)*scheduledPolicyPageSize)
	o.Decisions = matching[offset:min(len(matching), offset+scheduledPolicyPageSize)]
	o.Page = &scheduledPolicyDecisionPage{
		Day: query.day, Ticker: query.ticker, Offset: offset, Limit: scheduledPolicyPageSize, Total: len(matching),
		Days: days, Tickers: tickers, Summary: summary,
	}
	return &o
}

type scheduledPolicyView struct {
	Schema              string                              `json:"schema"`
	Status              string                              `json:"status"`
	ReadOnly            bool                                `json:"readOnly"`
	ExecutionAuthorized bool                                `json:"executionAuthorized"`
	ReportID            string                              `json:"reportID,omitempty"`
	CapturedAt          *time.Time                          `json:"capturedAt,omitempty"`
	BeforeDate          string                              `json:"beforeDateMSK,omitempty"`
	Observations        int                                 `json:"observations"`
	BookPairs           int                                 `json:"verifiedBookPairs"`
	CostComparison      *sampledCostView                    `json:"sampledCostComparison,omitempty"`
	CapitalRub          int                                 `json:"capitalRub,omitempty"`
	DevelopmentDays     int                                 `json:"developmentDays"`
	DevelopmentEvidence *scheduledPolicyDevelopmentEvidence `json:"developmentEvidence,omitempty"`
	RequiredDevelopment int                                 `json:"requiredDevelopmentDays,omitempty"`
	TestDays            int                                 `json:"testDays"`
	TestUnverified      *int                                `json:"testUnverifiedReplays,omitempty"`
	RequiredTestDays    int                                 `json:"requiredTestDays,omitempty"`
	RequiredTestCloses  int                                 `json:"requiredTestCloses,omitempty"`
	Rule                *scheduledPolicyRule                `json:"currentRule,omitempty"`
	Modes               []scheduledPolicyMode               `json:"modes,omitempty"`
	Filters             []scheduledPolicyFilterView         `json:"filters,omitempty"`
	SidewaysReplay      *scheduledPolicySidewaysReplay      `json:"sidewaysReplay,omitempty"`
	ReplayCoverage      *scheduledPolicyReplayCoverage      `json:"decisionReplayCoverage,omitempty"`
	DecisionOutcomes    *scheduledPolicyDecisionOutcomes    `json:"decisionOutcomes,omitempty"`
}

type scheduledPolicyReport struct {
	Schema              string                              `json:"schema"`
	Scope               string                              `json:"scope"`
	Status              string                              `json:"status"`
	BeforeDate          string                              `json:"beforeDateMSK"`
	ExecutionAuthorized *bool                               `json:"executionAuthorized"`
	ValidatedOOS        bool                                `json:"validatedOOS"`
	LiveApproved        bool                                `json:"liveApproved"`
	Observed            map[string]int                      `json:"observedDates"`
	Pairs               map[string]int                      `json:"verifiedBookPairsByDate"`
	CostComparison      *sampledCostReport                  `json:"sampledCostComparison"`
	Development         []string                            `json:"developmentDates"`
	DevelopmentEvidence *scheduledPolicyDevelopmentEvidence `json:"developmentEvidence"`
	Test                []string                            `json:"currentRuleTestDates"`
	TestUnverified      *int                                `json:"testUnverifiedReplays"`
	RequiredDevelopment int                                 `json:"requiredDevelopmentDays"`
	RequiredTestDays    int                                 `json:"requiredTestDays"`
	RequiredTestCloses  int                                 `json:"requiredTestCloses"`
	CapitalRub          int                                 `json:"capitalRub"`
	Rule                *scheduledPolicyRule                `json:"currentRule"`
	ReplayCoverage      *scheduledPolicyReplayCoverage      `json:"decisionReplayCoverage"`
	DecisionOutcomes    *scheduledPolicyDecisionOutcomes    `json:"decisionOutcomes"`
	SidewaysReplay      *struct {
		scheduledPolicySidewaysReplay
		SHA256 string `json:"replaySHA256"`
	} `json:"verifiedHardSidewaysReplay"`
	Filters map[string]struct {
		scheduledPolicyFilterCounts
		GainRub string `json:"gainRub"`
		LossRub string `json:"lossRub"`
	} `json:"sampledOutcomesByFilter"`
	Modes map[string]struct {
		Entries  int     `json:"entries"`
		Closed   int     `json:"closed"`
		Net      *string `json:"fullyClosedNetRub"`
		Drawdown string  `json:"sampledDrawdownPct"`
	} `json:"currentRulePortfolios"`
}

func (d *dashboard) apiScheduledRejectedPolicy(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().Unmap().IsLoopback() {
		http.Error(w, "local connection required", http.StatusForbidden)
		return
	}
	query, ok := scheduledPolicyQuery(r.URL.RawQuery)
	if !ok {
		http.Error(w, "invalid trading day, ticker or page", http.StatusBadRequest)
		return
	}
	view := scheduledPolicyView{Schema: "sandbox-rejected-policy-view-v1", ReadOnly: true, Status: "sandbox_unavailable"}
	if d.eng != nil && d.researchRoot != "" && executionEnvironment(d.br) == "SANDBOX" {
		if account := submissionAccountSHA256(d.br); account != "" {
			view = readScheduledRejectedPolicy(d.researchRoot, account, time.Now(), view, query)
		}
	}
	writeJSON(w, view)
}

func scheduledPolicyQuery(raw string) (scheduledPolicyPageQuery, bool) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return scheduledPolicyPageQuery{}, false
	}
	var query scheduledPolicyPageQuery
	for key, value := range values {
		if len(value) != 1 {
			return query, false
		}
		switch key {
		case "day":
			day, err := time.Parse(time.DateOnly, value[0])
			if err != nil || day.Year() < 1 || day.Format(time.DateOnly) != value[0] {
				return query, false
			}
			query.day = value[0]
		case "ticker":
			if len(value[0]) > 32 || !behaviorTickerPattern.MatchString(value[0]) {
				return query, false
			}
			query.ticker = value[0]
		case "offset":
			offset, err := strconv.ParseUint(value[0], 10, 31)
			if err != nil || offset%scheduledPolicyPageSize != 0 {
				return query, false
			}
			query.offset = int(offset)
		default:
			return query, false
		}
	}
	return query, true
}

func readScheduledRejectedPolicy(root, account string, now time.Time, view scheduledPolicyView, query scheduledPolicyPageQuery) scheduledPolicyView {
	pilot := filepath.Join(root, "data/sandbox-tests/SFB1/pilot-20261118")
	folder := filepath.Join(pilot, "rejected-policy")
	view.Status = "unverified_report"
	pointer, err := researchstore.ReadFile(filepath.Join(folder, "latest.json"), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		view.Status = "awaiting_report"
	}
	if err != nil {
		return view
	}
	var latest struct {
		Schema              string `json:"schema"`
		InputID             string `json:"inputID"`
		ReportSHA256        string `json:"reportSHA256"`
		Status              string `json:"status"`
		BeforeDate          string `json:"beforeDateMSK"`
		ExecutionAuthorized *bool  `json:"executionAuthorized"`
	}
	if strictjson.Check(pointer) != nil || json.Unmarshal(pointer, &latest) != nil ||
		latest.Schema != scheduledPolicySchema || latest.ExecutionAuthorized == nil || *latest.ExecutionAuthorized ||
		!decisionValidHash(latest.InputID) || !decisionValidHash(latest.ReportSHA256) {
		return view
	}
	raw, err := researchstore.ReadFile(filepath.Join(folder, "runs", latest.InputID+".json"), 16<<20)
	if err != nil || researchstore.Hash(raw) != latest.ReportSHA256 || strictjson.Check(raw) != nil {
		return view
	}
	var run struct {
		Schema    string `json:"schema"`
		InputID   string `json:"inputID"`
		Snapshots []struct {
			Launch   string    `json:"launch"`
			Through  time.Time `json:"through"`
			Identity struct {
				LaunchSHA256 string `json:"launchSHA256"`
			} `json:"launchIdentity"`
		} `json:"snapshots"`
		Report scheduledPolicyReport `json:"report"`
	}
	if json.Unmarshal(raw, &run) != nil || run.Schema != scheduledPolicySchema || run.InputID != latest.InputID ||
		run.Report.Status != latest.Status || run.Report.BeforeDate != latest.BeforeDate || len(run.Snapshots) == 0 {
		return view
	}
	var captured time.Time
	for _, snapshot := range run.Snapshots {
		if !policyLaunchName.MatchString(snapshot.Launch) || snapshot.Through.IsZero() || snapshot.Through.After(now) {
			return view
		}
		started, err := researchstore.ReadFile(filepath.Join(pilot, "dashboard-release", snapshot.Launch, "started.json"), 1<<20)
		var launch struct {
			AccountSHA256 string    `json:"accountSHA256"`
			At            time.Time `json:"at"`
		}
		if err != nil || researchstore.Hash(started) != snapshot.Identity.LaunchSHA256 || strictjson.Check(started) != nil ||
			json.Unmarshal(started, &launch) != nil || launch.At.IsZero() || launch.At.After(snapshot.Through) ||
			!decisionValidHash(launch.AccountSHA256) {
			return view
		}
		if launch.AccountSHA256 != account {
			view.Status = "different_account"
			return view
		}
		if snapshot.Through.After(captured) {
			captured = snapshot.Through
		}
	}
	if latest.BeforeDate != decisionAuditDate(captured) {
		return view
	}
	if outcomes := run.Report.DecisionOutcomes; outcomes != nil && len(outcomes.Decisions) > 0 &&
		outcomes.Decisions[0].At.After(captured) {
		return view
	}
	result, ok := run.Report.projection(view)
	if !ok {
		return view
	}
	if outcomes := result.DecisionOutcomes; outcomes != nil {
		result.DecisionOutcomes = outcomes.page(query)
	}
	result.CapturedAt, result.ReportID = &captured, latest.InputID
	return result
}

func (p scheduledPolicyReport) projection(view scheduledPolicyView) (scheduledPolicyView, bool) {
	if p.Schema != "sandbox-rejected-policy-walk-forward-v1" || p.Scope != "sampled_rejections_single_account" ||
		p.ValidatedOOS || p.LiveApproved || p.ExecutionAuthorized == nil || *p.ExecutionAuthorized || p.CapitalRub <= 0 ||
		p.RequiredDevelopment <= 0 || p.RequiredTestDays <= 0 || p.RequiredTestCloses <= 0 ||
		len(p.Development) > p.RequiredDevelopment {
		return view, false
	}
	switch p.Status {
	case "collecting_development_dates":
		if p.Rule != nil || len(p.Development) >= p.RequiredDevelopment {
			return view, false
		}
	case "no_rule_with_complete_positive_development_portfolio":
		if p.Rule != nil || len(p.Development) != p.RequiredDevelopment {
			return view, false
		}
	case "collecting_dates_for_current_rule", "insufficient_prospective_evidence",
		"missing_book_evidence", "missing_replay_evidence", "outperformed_by_cash", "positive_sampled_portfolio_diagnostic":
		if p.Rule == nil || rejectedBookSchemaFor(p.Rule.Filter) == "" || !p.Rule.validVeto() ||
			len(p.Development) != p.RequiredDevelopment {
			return view, false
		}
		if p.Rule.MinimumScore != nil {
			switch *p.Rule.MinimumScore {
			case "0.80", "0.65", "0.55", "0.45":
			default:
				return view, false
			}
		}
	default:
		return view, false
	}
	if p.Rule == nil && len(p.Test) != 0 {
		return view, false
	}
	for day, count := range p.Observed {
		if _, err := time.Parse(time.DateOnly, day); err != nil || day > p.BeforeDate || count <= 0 || count > 288 {
			return view, false
		}
		view.Observations += count
	}
	for day, count := range p.Pairs {
		if count <= 0 || count > p.Observed[day] {
			return view, false
		}
		view.BookPairs += count
	}
	if p.CostComparison != nil {
		var ok bool
		view.CostComparison, ok = p.CostComparison.projection(p.Pairs, view.BookPairs)
		if !ok {
			return view, false
		}
	}
	if p.Filters != nil {
		if len(p.Filters) != len(rejectedResearchFilters) {
			return view, false
		}
		total := 0
		for _, filter := range rejectedResearchFilters {
			item, ok := p.Filters[filter]
			c := item.scheduledPolicyFilterCounts
			remaining := c.Observations
			if !ok || remaining < 0 || remaining > view.Observations {
				return view, false
			}
			for _, count := range []int{c.Positive, c.Negative, c.Flat, c.NoEntry, c.Unresolved} {
				if count < 0 || count > remaining {
					return view, false
				}
				remaining -= count
			}
			gain, gainErr := strconv.ParseFloat(item.GainRub, 64)
			loss, lossErr := strconv.ParseFloat(item.LossRub, 64)
			if remaining != 0 || gainErr != nil || lossErr != nil || !fillNumber(gain) || !fillNumber(loss) ||
				gain < 0 || loss < 0 || (gain > 0) != (c.Positive > 0) || (loss > 0) != (c.Negative > 0) {
				return view, false
			}
			total += c.Observations
			view.Filters = append(view.Filters, scheduledPolicyFilterView{c, filter, gain, loss})
		}
		if total != view.Observations {
			return view, false
		}
	}
	if replay := p.SidewaysReplay; replay != nil {
		if !decisionValidHash(replay.SHA256) || replay.Observations <= 0 || replay.Observations > view.Observations ||
			replay.Excluded < 0 || replay.Excluded > replay.Observations {
			return view, false
		}
		remaining := replay.Excluded
		for filter, count := range replay.NextFilters {
			if filter == "" || count <= 0 || count > remaining {
				return view, false
			}
			remaining -= count
		}
		if remaining != 0 {
			return view, false
		}
		view.SidewaysReplay = &replay.scheduledPolicySidewaysReplay
	}
	if coverage := p.ReplayCoverage; coverage != nil {
		remaining := view.Observations
		for _, count := range []int{coverage.BuyDecisions, coverage.OtherBlocks, coverage.Unverified} {
			if count < 0 || count > remaining {
				return view, false
			}
			remaining -= count
		}
		if remaining != 0 {
			return view, false
		}
		view.ReplayCoverage = coverage
	}
	if outcomes := p.DecisionOutcomes; outcomes != nil {
		if !outcomes.matches(view.Observations, view.ReplayCoverage) {
			return view, false
		}
		view.DecisionOutcomes = outcomes
	}
	for _, dates := range [][]string{p.Development, p.Test} {
		previous := ""
		for _, day := range dates {
			if day <= previous || day >= p.BeforeDate || p.Observed[day] == 0 {
				return view, false
			}
			previous = day
		}
	}
	replayMissing := false
	if p.TestUnverified != nil {
		var observed int
		for _, day := range p.Test {
			observed += p.Observed[day]
		}
		if p.Rule == nil || *p.TestUnverified < 0 || *p.TestUnverified > observed {
			return view, false
		}
		replayMissing = *p.TestUnverified > 0
		view.TestUnverified = p.TestUnverified
	}
	if (p.Status == "missing_replay_evidence" && !replayMissing) ||
		(replayMissing && p.Status != "missing_replay_evidence" && p.Status != "insufficient_prospective_evidence") {
		return view, false
	}
	if evidence := p.DevelopmentEvidence; evidence != nil {
		if evidence.ConfirmedOrders < 0 || evidence.ConfirmedOrders > len(p.Development)*288 ||
			evidence.MaxClosed < 0 || evidence.MaxClosed > evidence.ConfirmedOrders || evidence.RequiredClosures <= 0 ||
			p.Rule != nil && evidence.MaxClosed < evidence.RequiredClosures {
			return view, false
		}
		// With a registered rule the evidence refers to the original training
		// snapshot. Later observations can change the current report's coverage.
		if p.Rule == nil {
			var observations int
			for _, day := range p.Development {
				observations += p.Observed[day]
			}
			if evidence.ConfirmedOrders > observations ||
				p.ReplayCoverage != nil && evidence.ConfirmedOrders > p.ReplayCoverage.BuyDecisions {
				return view, false
			}
		}
		if count := evidence.UnverifiedReplays; count != nil &&
			(*count < 0 || *count > len(p.Development)*288-evidence.ConfirmedOrders) {
			return view, false
		}
		view.DevelopmentEvidence = evidence
	} else if p.Rule != nil && p.Rule.Veto != "" {
		return view, false
	}
	if p.Rule != nil && len(p.Test) > 0 {
		for _, key := range []string{"ordinary", "adaptive", "fixed_2_percent"} {
			mode, ok := p.Modes[key]
			drawdown, err := strconv.ParseFloat(mode.Drawdown, 64)
			if !ok || err != nil || !fillNumber(drawdown) || drawdown < 0 || drawdown > 100 ||
				mode.Closed < 0 || mode.Entries < mode.Closed || mode.Entries > view.Observations {
				return view, false
			}
			result := scheduledPolicyMode{Mode: key, Entries: mode.Entries, Closed: mode.Closed, DrawdownPct: drawdown}
			if mode.Net != nil {
				if replayMissing {
					return view, false
				}
				net, err := strconv.ParseFloat(*mode.Net, 64)
				if err != nil || !fillNumber(net) {
					return view, false
				}
				result.NetRub = &net
			}
			view.Modes = append(view.Modes, result)
		}
	}
	view.Status, view.BeforeDate, view.CapitalRub, view.Rule = p.Status, p.BeforeDate, p.CapitalRub, p.Rule
	view.DevelopmentDays, view.RequiredDevelopment = len(p.Development), p.RequiredDevelopment
	view.TestDays, view.RequiredTestDays, view.RequiredTestCloses = len(p.Test), p.RequiredTestDays, p.RequiredTestCloses
	return view, true
}

func (o scheduledPolicyDecisionOutcomes) matches(observations int, coverage *scheduledPolicyReplayCoverage) bool {
	counts := map[string]int{
		"missed_gain": 0, "avoided_loss": 0, "flat": 0, "no_fill": 0,
		"execution_unknown": 0, "other_block": 0, "replay_unknown": 0,
	}
	if coverage == nil || len(o.Decisions) != observations || len(o.Counts) != len(counts) {
		return false
	}
	seen := make(map[string]bool, len(o.Decisions))
	modelsPresent := len(o.Decisions) > 0 && o.Decisions[0].BookModel != nil
	var gain, loss float64
	for i, row := range o.Decisions {
		if !decisionValidHash(row.ID) || seen[row.ID] || len(row.Ticker) > 32 || !behaviorTickerPattern.MatchString(row.Ticker) ||
			rejectedBookSchemaFor(row.Filter) == "" || row.At.IsZero() ||
			(row.BookModel != nil) != modelsPresent || modelsPresent && !row.BookModel.valid() {
			return false
		}
		if i > 0 {
			prev := o.Decisions[i-1]
			if row.At.After(prev.At) || row.At.Equal(prev.At) && row.ID >= prev.ID {
				return false
			}
		}
		seen[row.ID] = true
		if _, ok := counts[row.Status]; !ok {
			return false
		}
		if row.PartialExit != nil && (row.Status != "execution_unknown" || !row.PartialExit.valid(row.Reason)) {
			return false
		}
		counts[row.Status]++
		switch row.Status {
		case "missed_gain", "avoided_loss", "flat":
			if row.NetRub == nil || row.Shares <= 0 || row.Reason != "" {
				return false
			}
			net := *row.NetRub
			if !fillNumber(net) || (net > 0) != (row.Status == "missed_gain") ||
				(net < 0) != (row.Status == "avoided_loss") {
				return false
			}
			gain += max(net, 0)
			loss += max(-net, 0)
		default:
			if row.NetRub != nil || row.Shares != 0 {
				return false
			}
		}
	}
	for status, expected := range counts {
		if got, ok := o.Counts[status]; !ok || got != expected {
			return false
		}
	}
	return coverage.OtherBlocks == counts["other_block"] && coverage.Unverified == counts["replay_unknown"] &&
		coverage.BuyDecisions == observations-coverage.OtherBlocks-coverage.Unverified &&
		fillNumber(o.GainRub) && fillNumber(o.LossRub) && o.GainRub >= 0 && o.LossRub >= 0 &&
		math.Abs(gain-o.GainRub) <= 1e-9+gain*1e-12 && math.Abs(loss-o.LossRub) <= 1e-9+loss*1e-12
}
