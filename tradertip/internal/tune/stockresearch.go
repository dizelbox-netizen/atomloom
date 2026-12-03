package tune

// Stock research evaluates forward-price labels. It does not simulate orders,
// estimate return on capital, or authorize a trading policy.
import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

const StockHypothesisScope = "development_label_hypothesis_not_portfolio_return"
const StockTrialsPerTicker = 15 // cash/base comparison plus 14 single-axis rules

type StockResearchWindows struct {
	Start, DevelopmentEnd, ValidationMid, End time.Time
}

func (w StockResearchWindows) Valid() bool {
	return !w.Start.IsZero() && w.Start.Before(w.DevelopmentEnd) && w.DevelopmentEnd.Before(w.ValidationMid) && w.ValidationMid.Before(w.End)
}

func StockWindowsFromDays(days []string) (StockResearchWindows, error) {
	unique := map[string]bool{}
	for _, day := range days {
		unique[day] = true
	}
	ordered := make([]string, 0, len(unique))
	for day := range unique {
		ordered = append(ordered, day)
	}
	sort.Strings(ordered)
	if len(ordered) < 8 {
		return StockResearchWindows{}, fmt.Errorf("at least eight observed session dates required")
	}
	cut := len(ordered) * 7 / 10
	mid := cut + (len(ordered)-cut)/2
	zone := time.FixedZone("MSK", 3*3600)
	parsed := make([]time.Time, len(ordered))
	for i, day := range ordered {
		at, e := time.ParseInLocation("2006-01-02", day, zone)
		if e != nil || at.Format("2006-01-02") != day {
			return StockResearchWindows{}, fmt.Errorf("invalid observed session date")
		}
		parsed[i] = at
	}
	w := StockResearchWindows{Start: parsed[0], DevelopmentEnd: parsed[cut], ValidationMid: parsed[mid], End: parsed[len(parsed)-1].AddDate(0, 0, 1)}
	if !w.Valid() {
		return w, fmt.Errorf("separate observed stock windows required")
	}
	return w, nil
}

type StockResearchBase struct{ MinScore, RVOL, CompositeGate float64 }
type StockSearchBudget struct{ MaxTrials int }
type StockLabelMetrics struct {
	N, Sessions          int
	Sum                  float64
	Mean, PerOpportunity *float64
}
type StockRuleTrial struct {
	Rule     StockRule
	Labels   StockLabelMetrics
	Decision string
}
type StockHypothesis struct {
	Rule               StockRule
	Baseline, Selected StockLabelMetrics
	Decision           string
}
type StockResearchSelection struct {
	Schema, Scope, ID string
	Windows           StockResearchWindows
	Base              StockResearchBase
	Budget            StockSearchBudget
	Trials            []StockRuleTrial
	Candidates        []StockHypothesis
	Rejected          map[string]string
	Purged            int
}
type StockLabelWindow struct {
	From, Until        time.Time
	Baseline, Selected StockLabelMetrics
	Purged             int
	Status             string
}
type StockRuleDiagnostic struct {
	Scope, SelectionID, Status string
	Windows                    []StockLabelWindow
	IndependentObservations    string
}

// Legacy scalar fields are retained for readers of v1 files. New hypotheses
// cannot serialize missing conditional means as measured zero returns.
func (r StockRule) MarshalJSON() ([]byte, error) {
	type alias StockRule
	if r.MeasurementScope != StockHypothesisScope {
		return json.Marshal(alias(r))
	}
	var base, tuned *float64
	var n *int
	if r.Diagnostic != nil {
		baseN, tunedN := 0, 0
		for _, w := range r.Diagnostic.Windows {
			baseN += w.Baseline.N
			tunedN += w.Selected.N
		}
		if baseN > 0 {
			base = &r.BaseExp
		}
		if tunedN > 0 {
			tuned = &r.TunedExp
		}
		n = &r.TestN
	}
	return json.Marshal(struct {
		*alias
		Base  *float64 `json:"baseExp"`
		Tuned *float64 `json:"tunedExp"`
		N     *int     `json:"testN"`
	}{(*alias)(&r), base, tuned, n})
}

func stockFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func stockSelectionID(s StockResearchSelection) (string, error) {
	s.ID = ""
	raw, e := json.Marshal(s)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}
func validStockClock(p StockPoint) bool {
	return !p.SignalAt.IsZero() && p.LabelAt.After(p.SignalAt) && p.Day == p.SignalAt.In(time.FixedZone("MSK", 3*3600)).Format("2006-01-02")
}
func stockWindowPoints(points []StockPoint, from, until time.Time) ([]StockPoint, int, error) {
	var out []StockPoint
	purged := 0
	for _, p := range points {
		if !validStockClock(p) {
			return nil, 0, fmt.Errorf("stock label availability clock missing or inconsistent")
		}
		if p.SignalAt.Before(from) || !p.SignalAt.Before(until) {
			continue
		}
		if !p.LabelAt.Before(until) {
			purged++
			continue
		}
		if !stockFinite(p.Score) || !stockFinite(p.Composite) || !stockFinite(p.RVOL) || p.RVOL < 0 || !stockFinite(p.Fwd) {
			return nil, 0, fmt.Errorf("invalid stock label or features")
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].SignalAt.Equal(out[j].SignalAt) {
			return out[i].SignalAt.Before(out[j].SignalAt)
		}
		return out[i].LabelAt.Before(out[j].LabelAt)
	})
	for i := 1; i < len(out); i++ {
		if out[i].SignalAt.Equal(out[i-1].SignalAt) {
			return nil, 0, fmt.Errorf("duplicate stock opportunity clock")
		}
	}
	return out, purged, nil
}
func stockLabelMetrics(points []StockPoint, opportunities int) StockLabelMetrics {
	m := StockLabelMetrics{N: len(points)}
	days := map[string]bool{}
	for _, p := range points {
		m.Sum += p.Fwd
		days[p.Day] = true
	}
	m.Sessions = len(days)
	if m.N > 0 {
		v := m.Sum / float64(m.N)
		m.Mean = &v
	}
	if opportunities > 0 {
		v := m.Sum / float64(opportunities)
		m.PerOpportunity = &v
	}
	return m
}

// SelectStockHypotheses sees only labels whose outcomes are known before the
// fixed development boundary. Every baseline/candidate evaluation is retained.
func SelectStockHypotheses(points map[string][]StockPoint, windows StockResearchWindows, base StockResearchBase, budget StockSearchBudget) (*StockResearchSelection, error) {
	if !windows.Valid() || !stockFinite(base.MinScore) || !stockFinite(base.RVOL) || !stockFinite(base.CompositeGate) || base.MinScore < 0 || base.RVOL < 0 || base.CompositeGate < 0 || budget.MaxTrials <= 0 {
		return nil, fmt.Errorf("valid stock research windows, thresholds and budget required")
	}
	if len(points) > budget.MaxTrials/StockTrialsPerTicker {
		return nil, fmt.Errorf("declared stock search exceeds trial budget")
	}
	out := &StockResearchSelection{Schema: "stock-label-selection-v1", Scope: StockHypothesisScope, Windows: windows, Base: base, Budget: budget, Rejected: map[string]string{}}
	tickers := make([]string, 0, len(points))
	for tk := range points {
		tickers = append(tickers, tk)
	}
	sort.Strings(tickers)
	for _, tk := range tickers {
		if tk == "" {
			return nil, fmt.Errorf("stock ticker required")
		}
		train, purged, e := stockWindowPoints(points[tk], windows.Start, windows.DevelopmentEnd)
		if e != nil {
			return nil, e
		}
		out.Purged += purged
		baseline := filterPass(train, base.MinScore, base.RVOL, base.CompositeGate, StockRule{})
		bm := stockLabelMetrics(baseline, len(baseline))
		stamp := windows.DevelopmentEnd.In(time.FixedZone("MSK", 3*3600)).Format("2006-01-02")
		baseRule := StockRule{Ticker: tk, BuiltAt: stamp, MeasurementScope: StockHypothesisScope}
		out.Trials = append(out.Trials, StockRuleTrial{Rule: baseRule, Labels: bm, Decision: "baseline"})
		var best *StockRuleTrial
		for axis, cap := range []int{StockMaxMinScoreSteps, StockMaxRVOLSteps, StockMaxCompGateSteps} {
			for step := 1; step <= cap; step++ {
				rule := baseRule
				switch axis {
				case 0:
					rule.MinScoreSteps = step
				case 1:
					rule.RVOLSteps = step
				case 2:
					rule.CompGateSteps = step
				}
				kept := filterPass(baseline, base.MinScore, base.RVOL, base.CompositeGate, rule)
				m := stockLabelMetrics(kept, len(baseline))
				trial := StockRuleTrial{Rule: rule, Labels: m, Decision: "no_development_improvement"}
				if axis == 2 && base.CompositeGate <= 0 {
					trial.Decision = "base_gate_disabled"
				} else if bm.N < StockMinTrainN || bm.Sessions < 5 || m.N < StockMinTrainN/2 || m.Sessions < 5 {
					trial.Decision = "insufficient_development_observations"
				} else if m.PerOpportunity != nil && bm.PerOpportunity != nil && *m.PerOpportunity > math.Max(0, *bm.PerOpportunity)+1e-9 && (best == nil || *m.PerOpportunity > *best.Labels.PerOpportunity+1e-9) {
					trial.Decision = "development_improvement"
					copy := trial
					best = &copy
				}
				out.Trials = append(out.Trials, trial)
			}
		}
		if bm.N < StockMinTrainN || bm.Sessions < 5 {
			out.Rejected[tk] = "insufficient_development_observations"
			continue
		}
		if best != nil {
			rule := best.Rule
			rule.TrainN = best.Labels.N
			for i := range out.Trials {
				r := out.Trials[i].Rule
				if r.Ticker == rule.Ticker && r.MinScoreSteps == rule.MinScoreSteps && r.RVOLSteps == rule.RVOLSteps && r.CompGateSteps == rule.CompGateSteps {
					out.Trials[i].Decision = "selected_development_tightening"
				}
			}
			out.Candidates = append(out.Candidates, StockHypothesis{Rule: rule, Baseline: bm, Selected: best.Labels, Decision: "development_tightening_hypothesis"})
		} else if bm.Mean != nil && *bm.Mean < 0 {
			rule := baseRule
			rule.Forbid = true
			rule.TrainN = bm.N
			zero := 0.
			out.Candidates = append(out.Candidates, StockHypothesis{Rule: rule, Baseline: bm, Selected: StockLabelMetrics{PerOpportunity: &zero}, Decision: "development_no_trade_hypothesis_not_proof_all_rules_fail"})
		} else {
			out.Rejected[tk] = "no_development_improvement_over_base"
		}
	}
	id, e := stockSelectionID(*out)
	if e != nil {
		return nil, e
	}
	out.ID = id
	return out, nil
}

// AssessStockHypotheses never changes, removes or creates selected rules. It
// reports dependent forward labels, not execution/PnL or statistical admission.
func AssessStockHypotheses(selection *StockResearchSelection, points map[string][]StockPoint, minTestN int) (map[string]StockRuleDiagnostic, error) {
	if selection == nil || minTestN <= 0 {
		return nil, fmt.Errorf("frozen stock selection and positive diagnostic sample required")
	}
	id, e := stockSelectionID(*selection)
	if e != nil || id != selection.ID {
		return nil, fmt.Errorf("stock selection changed")
	}
	out := map[string]StockRuleDiagnostic{}
	bounds := []time.Time{selection.Windows.DevelopmentEnd, selection.Windows.ValidationMid, selection.Windows.End}
	for _, h := range selection.Candidates {
		d := StockRuleDiagnostic{Scope: "forward_label_diagnostic_not_portfolio_oos", SelectionID: selection.ID, Status: "DIAGNOSTIC_ONLY", IndependentObservations: "overlapping_labels_and_sessions_not_independent_trade_evidence"}
		for w := 0; w < 2; w++ {
			pts, purged, e := stockWindowPoints(points[h.Rule.Ticker], bounds[w], bounds[w+1])
			if e != nil {
				return nil, e
			}
			base := filterPass(pts, selection.Base.MinScore, selection.Base.RVOL, selection.Base.CompositeGate, StockRule{})
			kept := filterPass(base, selection.Base.MinScore, selection.Base.RVOL, selection.Base.CompositeGate, h.Rule)
			if h.Rule.Forbid {
				kept = nil
			}
			wm := StockLabelWindow{From: bounds[w], Until: bounds[w+1], Baseline: stockLabelMetrics(base, len(base)), Selected: stockLabelMetrics(kept, len(base)), Purged: purged, Status: "DIAGNOSTIC_ONLY"}
			if len(base) < (minTestN+1)/2 || wm.Baseline.Sessions < 2 || (!h.Rule.Forbid && len(kept) < (minTestN+1)/2) {
				wm.Status = "INSUFFICIENT_LABEL_OBSERVATIONS"
				d.Status = wm.Status
			}
			d.Windows = append(d.Windows, wm)
		}
		out[h.Rule.Ticker] = d
	}
	return out, nil
}
