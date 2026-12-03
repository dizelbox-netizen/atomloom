package researchactivity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// SignalGroup retains equal-signal price observations, including censoring.
// The null portfolio-return field is required: these are not executable trades.
type SignalGroup struct {
	Observations    *int            `json:"observations"`
	Eligible        *int            `json:"eligible"`
	Censored        *int            `json:"censored"`
	Censoring       map[string]int  `json:"censoring"`
	Dates           *int            `json:"dates_with_observations"`
	Raw             *float64        `json:"mean_raw_bps"`
	Median          *float64        `json:"median_raw_bps"`
	Control         *float64        `json:"mean_control_bps"`
	Excess          *float64        `json:"mean_excess_bps"`
	HurdleFraction  *float64        `json:"raw_above_declared_hurdle_fraction"`
	PortfolioReturn json.RawMessage `json:"actual_portfolio_return"`
}
type SignalConfidence struct {
	Low         *float64 `json:"low_bps"`
	High        *float64 `json:"high_bps"`
	Issue       string   `json:"issue"`
	Method      string   `json:"method"`
	Block       int      `json:"block_dates"`
	Replicates  int      `json:"replicates"`
	Seed        int      `json:"seed"`
	Family      int      `json:"family_tests"`
	Coverage    *float64 `json:"nominal_family_coverage"`
	Dates       *int     `json:"dates_with_entries"`
	MarketDates *int     `json:"market_dates"`
	Valid       *int     `json:"valid_replicates"`
}
type SignalWindow struct {
	Window     string                 `json:"window"`
	From       time.Time              `json:"from"`
	Until      time.Time              `json:"until"`
	Groups     map[string]SignalGroup `json:"groups"`
	Confidence SignalConfidence       `json:"confidence"`
}

var signalGroupKeys = []string{"all_logged_admissions", "scheduled", "rejected_before_schedule", "scheduled_without_request", "requested_with_fill", "requested_without_fill"}

func validSignalGroup(g SignalGroup) bool {
	if !count(g.Observations) || !count(g.Eligible) || !count(g.Censored) || *g.Eligible+*g.Censored != *g.Observations || !count(g.Dates) || *g.Dates > *g.Eligible || !bytes.Equal(bytes.TrimSpace(g.PortfolioReturn), []byte("null")) || len(g.Censoring) > 32 {
		return false
	}
	censored := 0
	for reason, n := range g.Censoring {
		if reason == "" || len(reason) > 128 || n < 1 || n > 10000000 {
			return false
		}
		censored += n
	}
	if censored != *g.Censored {
		return false
	}
	if *g.Eligible == 0 {
		return g.Raw == nil && g.Median == nil && g.Control == nil && g.Excess == nil && g.HurdleFraction == nil && *g.Dates == 0
	}
	return *g.Dates > 0 && bounded(g.Raw) && bounded(g.Median) && bounded(g.Control) && bounded(g.Excess) && math.Abs(*g.Raw-*g.Control-*g.Excess) < 1e-9 && bounded(g.HurdleFraction) && *g.HurdleFraction >= 0 && *g.HurdleFraction <= 1
}

func signalPartition(parent SignalGroup, children ...SignalGroup) bool {
	observations, eligible, censored := 0, 0, 0
	raw, control, excess := 0., 0., 0.
	for _, g := range children {
		observations += *g.Observations
		eligible += *g.Eligible
		censored += *g.Censored
		if *g.Eligible > 0 {
			raw += *g.Raw * float64(*g.Eligible)
			control += *g.Control * float64(*g.Eligible)
			excess += *g.Excess * float64(*g.Eligible)
		}
	}
	if observations != *parent.Observations || eligible != *parent.Eligible || censored != *parent.Censored {
		return false
	}
	if eligible == 0 {
		return true
	}
	return math.Abs(raw-*parent.Raw*float64(eligible)) < 1e-6 && math.Abs(control-*parent.Control*float64(eligible)) < 1e-6 && math.Abs(excess-*parent.Excess*float64(eligible)) < 1e-6
}

func projectSignalGroups(s *snapshot, reg priceRegistration, cells map[string]priceCell, study *PriceStudy) error {
	var r struct {
		Executable  *bool `json:"controls_are_executable_strategy"`
		EqualWeight *bool `json:"means_are_equal_signal_weighted"`
		Horizon     int   `json:"horizon_minutes_after_signal"`
		Signals     *int  `json:"saved_admission_rows"`
		Rows        []struct {
			Window     string                 `json:"window"`
			From       time.Time              `json:"from_inclusive"`
			Until      time.Time              `json:"until_exclusive"`
			Data       string                 `json:"data_id"`
			Parameters string                 `json:"parameters_id"`
			Result     string                 `json:"result_id"`
			Groups     map[string]SignalGroup `json:"groups"`
			Confidence SignalConfidence       `json:"primary_confidence"`
		} `json:"windows"`
	}
	if checkedJSON(s.objects["result"], &r) != nil || !isFalse(r.Executable) || r.EqualWeight == nil || !*r.EqualWeight || r.Horizon != 15 || reg.Rules.SignalHorizon != 15 || !count(r.Signals) || len(r.Rows) != len(cells) || reg.Rules.Replicates != 4096 || reg.Rules.Family != 2 || reg.Rules.MinimumDates != 30 {
		return fmt.Errorf("activity signal-cohort scope invalid")
	}
	seen := map[string]bool{}
	for _, row := range r.Rows {
		cell, ok := cells[row.Window]
		if !ok || seen[row.Window] || !row.From.Equal(cell.From) || !row.Until.Equal(cell.Until) || row.Data != cell.ObservationsHash || row.Parameters != cell.ParametersHash || row.Result != cell.ResultHash || len(row.Groups) != len(signalGroupKeys) {
			return fmt.Errorf("activity signal-cohort source or group count invalid")
		}
		for _, key := range signalGroupKeys {
			g, ok := row.Groups[key]
			if !ok || !validSignalGroup(g) {
				return fmt.Errorf("activity signal-cohort group invalid")
			}
		}
		g := row.Groups
		if *g["requested_with_fill"].Observations != *cell.Trades || !signalPartition(g["all_logged_admissions"], g["scheduled"], g["rejected_before_schedule"]) || !signalPartition(g["scheduled"], g["scheduled_without_request"], g["requested_with_fill"], g["requested_without_fill"]) {
			return fmt.Errorf("activity signal-cohort partition differs")
		}
		c := row.Confidence
		if c.Method != "circular-moving-date-block-percentile" || c.Block != 5 || c.Replicates != reg.Rules.Replicates || c.Family != reg.Rules.Family || c.Seed != reg.Rules.Seed || c.Coverage == nil || *c.Coverage != .95 || !count(c.Dates) || *c.Dates != *g["all_logged_admissions"].Dates || !count(c.MarketDates) || *c.MarketDates < *c.Dates || !count(c.Valid) {
			return fmt.Errorf("activity signal-cohort interval provenance invalid")
		}
		if c.Issue == "" {
			if *c.Dates < reg.Rules.MinimumDates || *c.Valid != c.Replicates || !bounded(c.Low) || !bounded(c.High) || *c.Low > *c.High {
				return fmt.Errorf("activity signal-cohort interval invalid")
			}
		} else if c.Low != nil || c.High != nil || (c.Issue != "insufficient_dates" && c.Issue != "empty_resample") || c.Issue == "insufficient_dates" && (*c.Dates >= reg.Rules.MinimumDates || *c.Valid != 0) {
			return fmt.Errorf("activity unavailable signal-cohort interval invalid")
		}
		study.Signals += *g["all_logged_admissions"].Observations
		study.SignalWindows = append(study.SignalWindows, SignalWindow{row.Window, row.From, row.Until, g, c})
		seen[row.Window] = true
	}
	if study.Signals != *r.Signals {
		return fmt.Errorf("activity signal-cohort total differs")
	}
	study.Method = "SIGNAL_COHORT_MARKOUT"
	return nil
}
