package researchactivity

import (
	"fmt"
	"math"
	"math/big"
	"time"
)

// PriceStudy describes saved price observations. It has no monetary return or
// execution authority and contributes no attempts to the portfolio-run counter.
type PriceStudy struct {
	Method        string         `json:"method"`
	Cycles        int            `json:"cycles"`
	Markouts      []PriceMarkout `json:"markouts,omitempty"`
	Stages        []PriceStage   `json:"stages,omitempty"`
	Signals       int            `json:"signals,omitempty"`
	SignalWindows []SignalWindow `json:"signalWindows,omitempty"`
}
type PriceMarkout struct {
	Window        string   `json:"window"`
	Horizon       int      `json:"horizonMinutes"`
	Eligible      int      `json:"eligible"`
	Censored      int      `json:"censored"`
	Raw           *float64 `json:"rawBps"`
	Control       *float64 `json:"controlBps"`
	Excess        *float64 `json:"excessBps"`
	Low           *float64 `json:"lowBps"`
	High          *float64 `json:"highBps"`
	IntervalIssue string   `json:"intervalIssue,omitempty"`
}
type PriceMetric struct {
	Mean   string `json:"mean_bps"`
	Median string `json:"median_bps"`
}
type PriceStage struct {
	Window   string                 `json:"window"`
	From     time.Time              `json:"from"`
	Until    time.Time              `json:"until"`
	Eligible int                    `json:"eligible"`
	Censored int                    `json:"censored"`
	Metrics  map[string]PriceMetric `json:"metrics"`
}
type priceCell struct {
	Window           string
	From             time.Time
	Until            time.Time
	ObservationsHash string
	ParametersHash   string
	ResultHash       string
	Trades           *int
}
type priceRegistration struct {
	ID    string      `json:"id"`
	Cells []priceCell `json:"cells"`
	Rules struct {
		Horizons      []int `json:"horizons_minutes"`
		SignalHorizon int   `json:"horizon_minutes"`
		Replicates    int   `json:"bootstrap_replicates"`
		Seed          int   `json:"bootstrap_seed"`
		Family        int   `json:"nominal_family_tests"`
		MinimumDates  int   `json:"minimum_entry_dates"`
	} `json:"rules"`
}
type priceHeader struct {
	Schema         string `json:"schema"`
	Status         string `json:"status"`
	ResearchID     string `json:"research_id"`
	SourceID       string `json:"source_id"`
	CodeID         string `json:"source_go_code_id"`
	RegistrationID string `json:"registration_sha256"`
	Cycles         *int   `json:"saved_cycles"`
	NewRuns        *int   `json:"new_financial_runs"`
	Search         *int   `json:"optimization_passes"`
	Broker         *int   `json:"broker_calls"`
	Restarts       *int   `json:"trader_restarts"`
	Viewed         *bool  `json:"previously_viewed_data"`
	OOS            *bool  `json:"validated_oos"`
	Live           *bool  `json:"live_approved"`
	Execution      *bool  `json:"execution_authorized"`
}

func zero(n *int) bool  { return n != nil && *n == 0 }
func count(n *int) bool { return n != nil && *n >= 0 && *n <= 10000000 }
func bounded(v *float64) bool {
	return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) && math.Abs(*v) <= 1e8
}
func priceStudy(s *snapshot) (Facts, string, error) {
	f := Facts{Scope: "SAVED_ENTRY_PRICE_DIAGNOSTICS"}
	var h priceHeader
	var reg priceRegistration
	var code map[string]string
	if checkedJSON(s.objects["result"], &h) != nil || checkedJSON(s.objects["registration"], &reg) != nil || checkedJSON(s.objects["code"], &code) != nil ||
		h.Status != "DESCRIPTIVE_DIAGNOSTIC" || !digest(h.SourceID) || !digest(h.CodeID) || h.SourceID != Hash(s.objects["code"]) || h.RegistrationID != Hash(s.objects["registration"]) || code["registration.json"] != h.RegistrationID || h.ResearchID == "" || len(h.ResearchID) > 160 || h.ResearchID != reg.ID ||
		!count(h.Cycles) || !zero(h.NewRuns) || !zero(h.Search) || !zero(h.Broker) || !zero(h.Restarts) || h.Viewed == nil || !*h.Viewed || !isFalse(h.OOS) || !isFalse(h.Live) || !isFalse(h.Execution) || len(code) == 0 || len(code) > 100 || len(reg.Cells) == 0 || len(reg.Cells) > 100 {
		return f, "", fmt.Errorf("activity price diagnosis scope or provenance invalid")
	}
	for name, id := range code {
		if !sourcePath("research/"+name) || !digest(id) {
			return f, "", fmt.Errorf("activity diagnostic source manifest invalid")
		}
	}
	cells := map[string]priceCell{}
	total := 0
	for _, cell := range reg.Cells {
		_, exists := cells[cell.Window]
		if cell.Window == "" || len(cell.Window) > 40 || exists || cell.From.IsZero() || !cell.Until.After(cell.From) || !count(cell.Trades) || !digest(cell.ObservationsHash) || !digest(cell.ParametersHash) || !digest(cell.ResultHash) {
			return f, "", fmt.Errorf("activity diagnostic registered cell invalid")
		}
		total += *cell.Trades
		cells[cell.Window] = cell
	}
	if total != *h.Cycles {
		return f, "", fmt.Errorf("activity diagnostic cycle count differs")
	}
	f.SourceID, f.CodeID = h.SourceID, h.CodeID
	f.PriceStudy = &PriceStudy{Cycles: total}
	var err error
	switch h.Schema {
	case "saved-entry-price-markout-v1":
		err = projectMarkouts(s, reg, cells, f.PriceStudy)
	case "saved-entry-stage-attribution-v1":
		err = projectStages(s, cells, f.PriceStudy)
	case "saved-signal-cohort-markout-v1":
		err = projectSignalGroups(s, reg, cells, f.PriceStudy)
	default:
		err = fmt.Errorf("activity price diagnosis schema unavailable")
	}
	if err != nil {
		return Facts{}, "", err
	}
	return f, "RECORDED_DIAGNOSTIC", nil
}

func projectMarkouts(s *snapshot, reg priceRegistration, cells map[string]priceCell, study *PriceStudy) error {
	var r struct {
		Executable *bool `json:"controls_are_executable_strategy"`
		Rows       []struct {
			Window     string   `json:"window"`
			Horizon    int      `json:"horizon_minutes"`
			Data       string   `json:"source_data_id"`
			Parameters string   `json:"parameters_id"`
			Result     string   `json:"source_result_id"`
			Total      *int     `json:"total_cycles"`
			Eligible   *int     `json:"eligible_cycles"`
			Censored   *int     `json:"censored_cycles"`
			Raw        *float64 `json:"mean_raw_bps"`
			Control    *float64 `json:"mean_control_bps"`
			Excess     *float64 `json:"mean_excess_bps"`
			Confidence struct {
				Low   *float64 `json:"low_bps"`
				High  *float64 `json:"high_bps"`
				Issue string   `json:"issue"`
			} `json:"confidence"`
		} `json:"results"`
	}
	if checkedJSON(s.objects["result"], &r) != nil || !isFalse(r.Executable) || len(reg.Rules.Horizons) == 0 || len(reg.Rules.Horizons) > 16 || len(r.Rows) != len(cells)*len(reg.Rules.Horizons) {
		return fmt.Errorf("activity markout rows invalid")
	}
	horizons := map[int]bool{}
	for _, h := range reg.Rules.Horizons {
		if h < 1 || h > 60 || horizons[h] {
			return fmt.Errorf("activity markout horizons invalid")
		}
		horizons[h] = true
	}
	seen := map[string]bool{}
	for _, row := range r.Rows {
		cell, ok := cells[row.Window]
		key := fmt.Sprintf("%s/%d", row.Window, row.Horizon)
		if !ok || seen[key] || !horizons[row.Horizon] || row.Data != cell.ObservationsHash || row.Parameters != cell.ParametersHash || row.Result != cell.ResultHash || !count(row.Total) || *row.Total != *cell.Trades || !count(row.Eligible) || !count(row.Censored) || *row.Eligible+*row.Censored != *row.Total {
			return fmt.Errorf("activity markout identity or counts differ")
		}
		if *row.Eligible > 0 {
			if !bounded(row.Raw) || !bounded(row.Control) || !bounded(row.Excess) || math.Abs(*row.Raw-*row.Control-*row.Excess) > 1e-9 {
				return fmt.Errorf("activity markout mean identity differs")
			}
		} else if row.Raw != nil || row.Control != nil || row.Excess != nil {
			return fmt.Errorf("activity empty markout has metrics")
		}
		c := row.Confidence
		if c.Issue == "" {
			if !bounded(c.Low) || !bounded(c.High) || *c.Low > *c.High {
				return fmt.Errorf("activity markout interval invalid")
			}
		} else if (c.Issue != "insufficient_dates" && c.Issue != "empty_resample") || c.Low != nil || c.High != nil {
			return fmt.Errorf("activity unavailable interval invalid")
		}
		seen[key] = true
		study.Markouts = append(study.Markouts, PriceMarkout{row.Window, row.Horizon, *row.Eligible, *row.Censored, row.Raw, row.Control, row.Excess, c.Low, c.High, c.Issue})
	}
	study.Method = "POST_FILL_MARKOUT"
	return nil
}

var stageKeys = []string{"request_minus_signal", "open_minus_request", "high_minus_open", "paid_minus_high", "terminal_minus_paid", "terminal_minus_signal", "paid_minus_close", "high_minus_close", "terminal_minus_fill_close", "paid_minus_signal"}

func nearRat(a, b *big.Rat) bool {
	delta := new(big.Rat).Sub(a, b)
	delta.Abs(delta)
	tolerance, _ := new(big.Rat).SetString("0.00000000000000000000000000000000001")
	return delta.Cmp(tolerance) < 0
}
func projectStages(s *snapshot, cells map[string]priceCell, study *PriceStudy) error {
	var r struct {
		Executable  *bool  `json:"prices_are_executable_orders"`
		Horizon     int    `json:"horizon_minutes_after_fill"`
		Denominator string `json:"denominator"`
		EqualWeight *bool  `json:"means_are_equal_cycle_weighted"`
		Rows        []struct {
			Window     string                 `json:"window"`
			From       time.Time              `json:"from_inclusive"`
			Until      time.Time              `json:"until_exclusive"`
			Data       string                 `json:"data_id"`
			Parameters string                 `json:"parameters_id"`
			Result     string                 `json:"result_id"`
			Total      *int                   `json:"cycles"`
			Eligible   *int                   `json:"eligible_cycles"`
			Censored   *int                   `json:"censored_cycles"`
			Metrics    map[string]PriceMetric `json:"metrics"`
		} `json:"windows"`
	}
	if checkedJSON(s.objects["result"], &r) != nil || !isFalse(r.Executable) || r.Horizon != 15 || r.Denominator != "original_signal_close" || r.EqualWeight == nil || !*r.EqualWeight || len(r.Rows) != len(cells) {
		return fmt.Errorf("activity stage attribution scope invalid")
	}
	seen := map[string]bool{}
	for _, row := range r.Rows {
		cell, ok := cells[row.Window]
		if !ok || seen[row.Window] || !row.From.Equal(cell.From) || !row.Until.Equal(cell.Until) || row.Data != cell.ObservationsHash || row.Parameters != cell.ParametersHash || row.Result != cell.ResultHash || !count(row.Total) || *row.Total != *cell.Trades || !count(row.Eligible) || !count(row.Censored) || *row.Eligible+*row.Censored != *row.Total {
			return fmt.Errorf("activity stage identity or counts differ")
		}
		if *row.Eligible == 0 {
			if len(row.Metrics) != 0 {
				return fmt.Errorf("activity empty stage has metrics")
			}
			row.Metrics = map[string]PriceMetric{}
		} else {
			if len(row.Metrics) != len(stageKeys) {
				return fmt.Errorf("activity stage metric missing")
			}
			means := map[string]*big.Rat{}
			for _, key := range stageKeys {
				value, ok := row.Metrics[key]
				mean, err := money(value.Mean)
				median, err2 := money(value.Median)
				if !ok || err != nil || err2 != nil {
					return fmt.Errorf("activity stage metric invalid")
				}
				means[key] = mean
				if (key == "high_minus_open" || key == "paid_minus_high" || key == "paid_minus_close" || key == "high_minus_close") && (mean.Sign() < 0 || median.Sign() < 0) {
					return fmt.Errorf("activity adverse stage metric negative")
				}
			}
			sum := new(big.Rat)
			for _, key := range stageKeys[:5] {
				sum.Add(sum, means[key])
			}
			closePenalty := new(big.Rat).Add(means["high_minus_close"], means["paid_minus_high"])
			paidSignal := new(big.Rat).Sub(means["terminal_minus_signal"], means["terminal_minus_paid"])
			terminalClose := new(big.Rat).Sub(means["terminal_minus_signal"], means["paid_minus_signal"])
			terminalClose.Add(terminalClose, means["paid_minus_close"])
			if !nearRat(sum, means["terminal_minus_signal"]) || !nearRat(closePenalty, means["paid_minus_close"]) || !nearRat(paidSignal, means["paid_minus_signal"]) || !nearRat(terminalClose, means["terminal_minus_fill_close"]) {
				return fmt.Errorf("activity stage additive identity differs")
			}
		}
		seen[row.Window] = true
		study.Stages = append(study.Stages, PriceStage{row.Window, row.From, row.Until, *row.Eligible, *row.Censored, row.Metrics})
	}
	study.Method = "SIGNAL_REQUEST_FILL_ATTRIBUTION"
	return nil
}
