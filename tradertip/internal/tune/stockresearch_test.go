package tune

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func stockIsolationPoints(t *testing.T) (map[string][]StockPoint, StockResearchWindows, StockResearchBase) {
	t.Helper()
	points := map[string][]StockPoint{}
	var days []string
	for day := 1; day <= 20; day++ {
		d := time.Date(2026, 1, day, 0, 0, 0, 0, time.FixedZone("MSK", 3*3600)).Format("2006-01-02")
		days = append(days, d)
		points["A"] = append(points["A"], stockPoints(d, 30, true)...)
	}
	w, e := StockWindowsFromDays(days)
	if e != nil {
		t.Fatal(e)
	}
	return points, w, StockResearchBase{.6, .9, .25}
}

func TestStockIsolationFutureCannotChangeDevelopmentSelection(t *testing.T) {
	points, w, base := stockIsolationPoints(t)
	selected, e := SelectStockHypotheses(points, w, base, StockSearchBudget{MaxTrials: 15})
	if e != nil || len(selected.Candidates) != 1 || selected.Candidates[0].Rule.MinScoreSteps != 1 || len(selected.Trials) != 15 {
		t.Fatalf("nontrivial selection: %v %+v", e, selected)
	}
	original, _ := json.Marshal(selected)
	for i := range points["A"] {
		p := &points["A"][i]
		if !p.SignalAt.Before(w.DevelopmentEnd) {
			p.Fwd = -100
			p.Score = .01
			p.Composite = -10
			p.RVOL = 0
		}
	}
	changed, e := SelectStockHypotheses(points, w, base, StockSearchBudget{MaxTrials: 15})
	if e != nil {
		t.Fatal(e)
	}
	replayed, _ := json.Marshal(changed)
	if string(original) != string(replayed) {
		t.Fatal("forward labels changed development choice/trials")
	}
	d, e := AssessStockHypotheses(selected, points, 30)
	if e != nil || len(d) != 1 || len(d["A"].Windows) != 2 {
		t.Fatal(e)
	}
	after, _ := json.Marshal(selected)
	if string(original) != string(after) {
		t.Fatal("assessment rewrote selection")
	}
	rules := StockHypothesisRules(selected, d)
	if len(rules) != 1 || rules[0].Forbid || rules[0].MinScoreSteps != 1 || rules[0].Diagnostic.Status != "INSUFFICIENT_LABEL_OBSERVATIONS" {
		t.Fatal("future rewrote frozen gates or missing sample reported as pass")
	}
}

func TestStockIsolationDevelopmentOnlyNoTradeHypothesis(t *testing.T) {
	points, w, base := stockIsolationPoints(t)
	for i := range points["A"] {
		p := &points["A"][i]
		p.Score = .95
		p.Composite = .1
		p.Fwd = .3
		if !p.SignalAt.Before(w.DevelopmentEnd) {
			p.Fwd = -.3
		}
	}
	s, e := SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil || len(s.Candidates) != 0 {
		t.Fatalf("validation invented ban: %v %+v", e, s)
	}
	for i := range points["A"] {
		points["A"][i].Fwd = -.3
	}
	s, e = SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil || len(s.Candidates) != 1 || !s.Candidates[0].Rule.Forbid || s.Candidates[0].Rule.TrainN != 420 {
		t.Fatal("development no-trade hypothesis missing", e)
	}
	d, e := AssessStockHypotheses(s, points, 30)
	if e != nil {
		t.Fatal(e)
	}
	if d["A"].Status != "DIAGNOSTIC_ONLY" || d["A"].Windows[0].Selected.Mean != nil || d["A"].Windows[0].Selected.PerOpportunity == nil || *d["A"].Windows[0].Selected.PerOpportunity != 0 {
		t.Fatal("no-trade confused with measured profitable trades")
	}
}

func TestStockIsolationLabelBoundaryAndInvalidClocks(t *testing.T) {
	points, w, base := stockIsolationPoints(t)
	points["A"][0].LabelAt = w.DevelopmentEnd
	s, e := SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil || s.Purged != 1 || s.Trials[0].Labels.N != 419 {
		t.Fatal("label crossing development cutoff not purged", e)
	}
	points["A"][1].SignalAt = time.Time{}
	if _, e = SelectStockHypotheses(points, w, base, StockSearchBudget{15}); e == nil {
		t.Fatal("missing clock guessed")
	}
	points, w, base = stockIsolationPoints(t)
	points["A"][0].Fwd = math.NaN()
	if _, e = SelectStockHypotheses(points, w, base, StockSearchBudget{15}); e == nil {
		t.Fatal("NaN label admitted")
	}
	points, w, base = stockIsolationPoints(t)
	points["A"] = append(points["A"], points["A"][0])
	if _, e = SelectStockHypotheses(points, w, base, StockSearchBudget{15}); e == nil {
		t.Fatal("duplicate opportunity counted twice")
	}
}

func TestStockIsolationSharedPredicateAndOpportunityAccounting(t *testing.T) {
	p := StockPoint{Score: .95, Composite: -.15, RVOL: 1.5, Fwd: .5}
	if len(filterPass([]StockPoint{p}, .6, .9, .25, StockRule{})) != 1 || len(filterPass([]StockPoint{p}, .6, .9, .25, StockRule{CompGateSteps: 3})) != 0 {
		t.Fatal("wrong signed composite gate")
	}
	p.RVOL = .1
	if len(filterPass([]StockPoint{p}, .6, .9, .25, StockRule{})) != 0 {
		t.Fatal("base RVOL omitted")
	}
	points, w, base := stockIsolationPoints(t)
	before, _ := json.Marshal(points)
	s, e := SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil {
		t.Fatal(e)
	}
	h := s.Candidates[0]
	if math.Abs(*h.Baseline.PerOpportunity-.1) > 1e-12 || math.Abs(*h.Selected.PerOpportunity-.25) > 1e-12 || h.Selected.N != 210 || h.Selected.Sessions != 14 {
		t.Fatal("conditional mean confused with retained value per original opportunity")
	}
	after, _ := json.Marshal(points)
	if string(before) != string(after) {
		t.Fatal("research mutated caller data")
	}
}

func TestStockIsolationBudgetAndSelectionTamperingFailClosed(t *testing.T) {
	points, w, base := stockIsolationPoints(t)
	if _, e := SelectStockHypotheses(points, w, base, StockSearchBudget{14}); e == nil {
		t.Fatal("silent partial search")
	}
	s, e := SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil {
		t.Fatal(e)
	}
	s.Candidates[0].Rule.MinScoreSteps++
	if _, e := AssessStockHypotheses(s, points, 30); e == nil {
		t.Fatal("changed selection assessed")
	}
	if _, e := StockWindowsFromDays([]string{"2026-01-01"}); e == nil {
		t.Fatal("insufficient windows accepted")
	}
}

func TestStockIsolationSessionCountAndMissingMeans(t *testing.T) {
	points, w, base := stockIsolationPoints(t)
	for i := range points["A"] {
		p := &points["A"][i]
		p.SignalAt = w.Start.Add(10*time.Hour + time.Duration(i)*time.Second)
		p.LabelAt = p.SignalAt.Add(time.Second)
		p.Day = p.SignalAt.Format("2006-01-02")
	}
	s, e := SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil || len(s.Candidates) != 0 || s.Rejected["A"] != "insufficient_development_observations" {
		t.Fatal("correlated single-session labels became independent evidence", e)
	}
	points, w, base = stockIsolationPoints(t)
	s, e = SelectStockHypotheses(points, w, base, StockSearchBudget{15})
	if e != nil {
		t.Fatal(e)
	}
	d, e := AssessStockHypotheses(s, nil, 30)
	if e != nil {
		t.Fatal(e)
	}
	if d["A"].Windows[0].Baseline.Mean != nil || d["A"].Status != "INSUFFICIENT_LABEL_OBSERVATIONS" {
		t.Fatal("missing future became measured zero")
	}
	raw, _ := json.Marshal(d)
	if !reflect.DeepEqual(s.Windows, w) || len(raw) == 0 {
		t.Fatal("window mutation")
	}
	rules := StockHypothesisRules(s, d)
	raw, e = json.Marshal(rules[0])
	if e != nil {
		t.Fatal(e)
	}
	var encoded map[string]interface{}
	if json.Unmarshal(raw, &encoded) != nil || encoded["baseExp"] != nil || encoded["tunedExp"] != nil {
		t.Fatal("missing conditional means serialized as zero")
	}
}
