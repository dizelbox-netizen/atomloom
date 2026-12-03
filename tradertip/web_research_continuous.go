package main

import (
	"fmt"
	"math"
	"time"
)

// A closed research batch is evidence, never permission to trade. It has its
// own data/code identities; the older publication remains a separate scope.
type researchContinuousEvidence struct {
	Schema                     string    `json:"schema"`
	Status                     string    `json:"status"`
	CycleID                    string    `json:"cycleID"`
	HypothesisID               string    `json:"hypothesisID"`
	Period                     []string  `json:"period"`
	CapitalRub                 float64   `json:"capitalRub"`
	DataID                     string    `json:"dataID"`
	AuditSHA256                string    `json:"auditSHA256"`
	CodeID                     string    `json:"codeID"`
	ProtocolSHA256             string    `json:"protocolSHA256"`
	ReviewSHA256               string    `json:"reviewSHA256"`
	ReviewSourceID             string    `json:"reviewSourceID"`
	ExperimentIDs              []string  `json:"experimentIDs"`
	SourceRows                 int       `json:"sourceRows"`
	RegularBars                int       `json:"regularBars"`
	SourceSymbols              []string  `json:"sourceSymbols"`
	PortfolioRuns              int       `json:"portfolioRuns"`
	PositiveNonCash            int       `json:"positiveNonCash"`
	FillsChecked               int       `json:"fillsChecked"`
	EquityPointsChecked        int       `json:"equityPointsChecked"`
	SoftwareTests              int       `json:"softwareTests"`
	MaximumCashErrorRub        *float64  `json:"maximumCashErrorRub"`
	ReviewCompletedAt          time.Time `json:"reviewCompletedAt"`
	OneCapitalAccount          *bool     `json:"oneCapitalAccount"`
	AnnualResets               *bool     `json:"annualResets"`
	PreviouslyInspected        *bool     `json:"previouslyInspected"`
	FullJSONVerified           *bool     `json:"fullJSONVerified"`
	BootstrapRecomputed        *bool     `json:"bootstrapRecomputed"`
	HistoricalMetadataAttested *bool     `json:"historicalMetadataAttested"`
	ExecutionAuthorized        *bool     `json:"executionAuthorized"`
	ValidatedOOS               *bool     `json:"validatedOOS"`
	LiveApproved               *bool     `json:"liveApproved"`
}

func validateResearchContinuous(r researchDashboardReport) error {
	c := r.ContinuousResearch
	if c == nil {
		return nil
	}
	bad := fmt.Errorf("invalid continuous research evidence")
	truth := func(v *bool) bool { return v != nil && *v }
	if c.Schema != "continuous-diagnostic-dashboard-v1" || c.Status != "COMPLETE_FIXED_DIAGNOSTIC" ||
		c.CycleID == "" || len(c.CycleID) > 128 || c.HypothesisID == "" || len(c.HypothesisID) > 128 ||
		len(c.Period) != 2 || c.CapitalRub != r.CapitalRub || c.PortfolioRuns != 10 || len(c.ExperimentIDs) != 10 ||
		c.SourceRows < 1 || c.SourceRows > 100_000_000 || c.RegularBars < 1 || c.RegularBars > c.SourceRows ||
		len(c.SourceSymbols) != 3 || c.SoftwareTests < 1 || c.SoftwareTests > 100_000 || c.FillsChecked < 0 ||
		c.EquityPointsChecked < 10 || c.EquityPointsChecked > 100_000_000 || c.PositiveNonCash < 0 || c.PositiveNonCash > 9 ||
		c.MaximumCashErrorRub == nil || !finiteResearchValue(*c.MaximumCashErrorRub) || *c.MaximumCashErrorRub < 0 || *c.MaximumCashErrorRub > 1e-6 ||
		c.ReviewCompletedAt.IsZero() || c.ReviewCompletedAt.After(time.Now().Add(time.Minute)) ||
		!truth(c.OneCapitalAccount) || !truth(c.PreviouslyInspected) || !truth(c.FullJSONVerified) || !truth(c.BootstrapRecomputed) ||
		!archiveFalse(c.AnnualResets) || !archiveFalse(c.HistoricalMetadataAttested) ||
		!archiveFalse(c.ExecutionAuthorized) || !archiveFalse(c.ValidatedOOS) || !archiveFalse(c.LiveApproved) {
		return bad
	}
	for _, value := range []string{c.DataID, c.AuditSHA256, c.CodeID, c.ProtocolSHA256, c.ReviewSHA256, c.ReviewSourceID} {
		if !validResearchHash(value) {
			return bad
		}
	}
	from, e1 := researchPeriodTime(c.Period[0])
	until, e2 := researchPeriodTime(c.Period[1])
	if e1 != nil || e2 != nil || !until.After(from) {
		return bad
	}
	symbols := map[string]bool{}
	for _, symbol := range c.SourceSymbols {
		if symbol == "" || symbols[symbol] {
			return bad
		}
		symbols[symbol] = true
	}
	wanted := map[string]bool{}
	for _, id := range c.ExperimentIDs {
		if id == "" || wanted[id] {
			return bad
		}
		wanted[id] = true
	}
	seen, candidates := map[string]bool{}, map[string]int{}
	positive, cash := 0, 0
	for _, row := range r.Experiments {
		if row.Cycle != c.CycleID {
			if wanted[row.ID] {
				return bad
			}
			continue
		}
		if !wanted[row.ID] || row.Phase != "continuous_diagnostic" || row.PeriodEndExclusive || len(row.Period) != 2 || row.Period[0] != c.Period[0] || row.Period[1] != c.Period[1] ||
			row.DataID != c.DataID || row.CodeID != c.CodeID || !validResearchHash(row.ParametersID) || row.EvidenceState != "NOT_OOS" {
			return bad
		}
		key := row.Candidate + "/" + row.Scenario
		if seen[key] {
			return bad
		}
		seen[key] = true
		if row.Candidate == "CASH" {
			cash++
			if row.Scenario != "base" || row.NetReturn != 0 || row.Trades != 0 || row.TurnoverRub != 0 || row.FeesRub != 0 || row.FrictionRub != 0 || row.Drawdown != 0 {
				return bad
			}
		} else {
			if row.Scenario != "base" && row.Scenario != "double_cost" && row.Scenario != "delay_1m" {
				return bad
			}
			candidates[row.Candidate]++
			if row.NetReturn > 0 {
				positive++
			}
		}
	}
	if len(seen) != 10 || len(candidates) != 3 || cash != 1 || positive != c.PositiveNonCash {
		return bad
	}
	for _, count := range candidates {
		if count != 3 {
			return bad
		}
	}
	// Keep the displayed reconciliation threshold explicit even if metadata
	// elsewhere in the snapshot is extended in a later release.
	if math.IsNaN(c.CapitalRub) || math.IsInf(c.CapitalRub, 0) {
		return bad
	}
	return nil
}
