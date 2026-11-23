// Individual stock rules are research proposals. Forward-label diagnostics do
// not establish executable portfolio returns or authorize active thresholds.
package tune

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
)

// StockTuneSchema — версия файла индивидуальных правил.
const StockTuneSchema = "stock-tune-v1"

// StockProfile — паспорт бумаги.
type StockProfile struct {
	Ticker     string  `json:"ticker"`
	Liquidity  float64 `json:"liquidity"`  // медианный оборот бара, ₽/мин
	RangePct   float64 `json:"rangePct"`   // медианный дневной размах, %
	Trendiness float64 `json:"trendiness"` // [0..1] продолжаемость часовых ходов
	RevertPct  float64 `json:"revertPct"`  // [0..1] возвраты к SMA20 после отклонения
	Days       int     `json:"days"`
}

// StockProfileSteps — капы ступеней индивидуальной настройки.
const (
	StockMaxMinScoreSteps = 6   // ×0.05 → до +0.30 к порогу балла
	StockMaxRVOLSteps     = 5   // ×0.10 → до +0.50 к порогу RVOL
	StockMaxCompGateSteps = 3   // ×0.05 → до −0.15 к порогу композит-гейта
	StockMinTrainN        = 100 // кандидатов бумаги на train — меньше не калибруем
	StockMinImprove       = 0.03
	StockMinImproveSum    = 0.05
)

// ProfileOf — паспорт по 5-м свечам за окно истории.
func ProfileOf(ticker string, candles []moex.Candle) StockProfile {
	p := StockProfile{Ticker: ticker}
	if len(candles) < 100 {
		return p
	}
	// Дни и их размахи.
	byDay := map[string][]moex.Candle{}
	var days []string
	for _, c := range candles {
		d := c.Begin.Format("2006-01-02")
		if _, ok := byDay[d]; !ok {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], c)
	}
	sort.Strings(days)
	p.Days = len(days)
	rngs := make([]float64, 0, len(days))
	lq := make([]float64, 0, len(candles))
	for _, d := range days {
		cs := byDay[d]
		hi, lo, op := 0.0, 0.0, cs[0].Open
		for _, c := range cs {
			if c.High > hi {
				hi = c.High
			}
			if lo == 0 || c.Low < lo {
				lo = c.Low
			}
			lq = append(lq, c.Close*float64(c.Volume)/5) // 5-м бар → ₽/мин
		}
		if op > 0 && hi > lo {
			rngs = append(rngs, (hi-lo)/op*100)
		}
	}
	p.RangePct = round2(medianF(rngs))
	p.Liquidity = round2(medianF(lq))
	// Трендовость: продолжаемость часовых ходов (шаг 12 баров = 1 час на 5м).
	agree, walks := 0, 0
	for i := 0; i+24 < len(candles); i += 6 {
		d1 := sign(candles[i+12].Close - candles[i].Close)
		d2 := sign(candles[i+24].Close - candles[i+12].Close)
		if d1 != 0 && d2 != 0 {
			walks++
			if d1 == d2 {
				agree++
			}
		}
	}
	if walks >= 30 {
		p.Trendiness = round2(float64(agree) / float64(walks))
	}
	// Возвратность: отклонение от SMA20 больше 1×ATR-эквивалента → вернулась ли
	// к средней за 12 баров (доля возвратов — характер «пилы»).
	sma := smaSeries(closes(candles), 20)
	back, devs := 0, 0
	for i := 20; i+12 < len(candles); i++ {
		dev := candles[i].Close - sma[i]
		atr := avgRange(candles[max(0, i-14):i])
		if atr <= 0 || math.Abs(dev) < atr {
			continue
		}
		devs++
		if sign(candles[i+12].Close-sma[i+12]) == -sign(dev) {
			back++
		}
	}
	if devs >= 30 {
		p.RevertPct = round2(float64(back) / float64(devs))
	}
	return p
}

// Character — характер движения бумаги (язык правил для журнала и UI).
func (p StockProfile) Character() string {
	switch {
	case p.RangePct >= 3:
		return "взвинченная"
	case p.Trendiness >= 0.56:
		return "трендовая"
	case p.RevertPct >= 0.56:
		return "пила"
	case p.Liquidity >= 300_000 && p.RangePct > 0 && p.RangePct <= 1.5:
		return "спокойная ликвидная"
	default:
		return "средняя"
	}
}

// StockRule — индивидуальное правило одной бумаги (только ужесточение).
type StockRule struct {
	MeasurementScope string               `json:"measurementScope,omitempty"`
	SelectionID      string               `json:"selectionId,omitempty"`
	ResearchAttempt  string               `json:"researchAttempt,omitempty"`
	PortfolioAttempt string               `json:"portfolioAttempt,omitempty"`
	Diagnostic       *StockRuleDiagnostic `json:"diagnostic,omitempty"`
	Ticker           string               `json:"ticker"`
	Character        string               `json:"character"`
	MinScoreSteps    int                  `json:"minScoreSteps"`    // ×0.05
	RVOLSteps        int                  `json:"rvolSteps"`        // ×0.10
	CompGateSteps    int                  `json:"compGateSteps"`    // ×0.05 (ужесточение порога)
	Forbid           bool                 `json:"forbid,omitempty"` // запрет бумаги целиком (ось «тикер X»; 15.10.2026)
	TrainN           int                  `json:"trainN"`
	TestN            int                  `json:"testN"`
	BaseExp          float64              `json:"baseExp"`  // % на кандидата (тест-окна), база
	TunedExp         float64              `json:"tunedExp"` // % на кандидата (тест-окна), с правилом
	BuiltAt          string               `json:"builtAt,omitempty"`
}

// StockPoint — кандидат входа бумаги с сырым NET-форвардом (конвертация
// из backtest.DiagPoint в CLI, без цикла зависимостей).
type StockPoint struct {
	Day               string
	SignalAt, LabelAt time.Time
	Composite         float64 // signed technical background; distinct from entry confidence
	Score             float64 // композит набора
	RVOL              float64
	Fwd               float64 // сырой результат горизонта, % (с издержками)
}

// stockRule — кандидат правила в переборе сетки (внутреннее).
type stockRule struct {
	rule     StockRule
	trainExp float64
}

// MineStockRules is a compatibility adapter for diagnostic research callers.
// It returns development hypotheses with later label diagnostics, never a release.
// Missing availability clocks reject the research instead of guessing outcomes.
func MineStockRules(points map[string][]StockPoint, baseScore, baseRvol, baseGate float64, minTestN int) []StockRule {
	var days []string
	for _, list := range points {
		for _, p := range list {
			days = append(days, p.Day)
		}
	}
	windows, e := StockWindowsFromDays(days)
	if e != nil {
		return nil
	}
	selected, e := SelectStockHypotheses(points, windows, StockResearchBase{baseScore, baseRvol, baseGate}, StockSearchBudget{MaxTrials: StockTrialsPerTicker * len(points)})
	if e != nil {
		return nil
	}
	diagnostics, e := AssessStockHypotheses(selected, points, minTestN)
	if e != nil {
		return nil
	}
	return StockHypothesisRules(selected, diagnostics)
}

// StockHypothesisRules copies selected rules; diagnostic outcomes cannot change
// ticker membership, bans or thresholds selected on development.
func StockHypothesisRules(selected *StockResearchSelection, diagnostics map[string]StockRuleDiagnostic) []StockRule {
	var out []StockRule
	for _, h := range selected.Candidates {
		rule := h.Rule
		rule.SelectionID = selected.ID
		if d, ok := diagnostics[rule.Ticker]; ok {
			copy := d
			copy.Windows = append([]StockLabelWindow(nil), d.Windows...)
			rule.Diagnostic = &copy
			var baseSum, tunedSum float64
			var baseN, tunedN int
			for _, w := range d.Windows {
				baseSum += w.Baseline.Sum
				baseN += w.Baseline.N
				tunedSum += w.Selected.Sum
				tunedN += w.Selected.N
			}
			rule.TestN = tunedN
			if baseN > 0 {
				rule.BaseExp = baseSum / float64(baseN)
			}
			if tunedN > 0 {
				rule.TunedExp = tunedSum / float64(tunedN)
			}
		}
		out = append(out, rule)
	}
	return out
}

// Shared predicate for development and forward label diagnostics. The bearish
// composite boundary is negative; a positive composite must not be vetoed.
func filterPass(pts []StockPoint, baseScore, baseRvol, baseGate float64, r StockRule) []StockPoint {
	if r.Forbid {
		return nil
	}
	lo := baseScore + float64(r.MinScoreSteps)*StepMinScore
	rvMin := baseRvol + float64(r.RVOLSteps)*StepRVOL
	gate := math.Max(.05, baseGate-float64(r.CompGateSteps)*StepMinScore)
	var keep []StockPoint
	for _, pt := range pts {
		if pt.Score < lo || (rvMin > 0 && pt.RVOL < rvMin) || (baseGate > 0 && pt.Composite <= -gate) {
			continue
		}
		keep = append(keep, pt)
	}
	return keep
}

// meanFwd — средний сырой NET-форвард (% на кандидата).
func meanFwd(pts []StockPoint) float64 {
	if len(pts) == 0 {
		return 0
	}
	s := 0.0
	for _, pt := range pts {
		s += pt.Fwd
	}
	return s / float64(len(pts))
}

// SaveStockTune — data/tune/stock-tune.json.
func SaveStockTune(dataDir string, rules []StockRule) error {
	if err := validateStockRules(rules); err != nil {
		return err
	}
	if rules == nil {
		rules = []StockRule{}
	}
	doc := struct {
		Schema  string      `json:"schema"`
		BuiltAt string      `json:"builtAt"`
		Rules   []StockRule `json:"rules"`
	}{Schema: "stock-tune-v1", BuiltAt: time.Now().Format(time.RFC3339), Rules: rules}
	b, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	p := filepath.Join(dataDir, "tune", "stock-tune.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return durablefile.Write(p, b, 0600)
}

// LoadStockTune — чтение файла индивидуальных правил (nil, если файла нет).
func LoadStockTune(dataDir string) []StockRule {
	rules, _ := ReadStockTune(dataDir)
	return rules
}

func ReadStockTune(dataDir string) ([]StockRule, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, "tune", "stock-tune.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Schema string      `json:"schema"`
		Rules  []StockRule `json:"rules"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if doc.Schema != StockTuneSchema || doc.Rules == nil {
		return nil, fmt.Errorf("invalid stock research schema")
	}
	if err := validateStockRules(doc.Rules); err != nil {
		return nil, err
	}
	return doc.Rules, nil
}

// ApplyStockTune is a legacy wrapper for ProposeStockTune; applied count is 0.
// Rules and their metrics are hypotheses, not release evidence.
func (p *LiveProvider) ApplyStockTune(rules []StockRule, at time.Time) int {
	p.ProposeStockTune(rules, at)
	return 0
}

func (p *LiveProvider) ProposeStockTune(rules []StockRule, at time.Time) (*PolicyProposal, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := validateStockRules(rules); err != nil {
		p.policyFailureLocked("stock-tune", err)
		return nil, err
	}
	planned := clonePolicyTable(p.tbl)
	planStockRules(planned, rules)
	return p.proposePolicyLocked("stock-tune", struct {
		Rules []StockRule
		Axes  map[string]*CellState
	}{rules, planned.Axes}, at)
}

// Missing research rules never remove existing restrictions.
func planStockRules(tbl *LiveTable, rules []StockRule) {
	for _, r := range rules {
		key := "тикер " + r.Ticker
		st := tbl.Axes[key]
		if st == nil {
			st = &CellState{StockSrc: true}
		}
		if r.MinScoreSteps > st.MinScoreSteps {
			st.MinScoreSteps = r.MinScoreSteps
		}
		if r.RVOLSteps > st.RVOLSteps {
			st.RVOLSteps = r.RVOLSteps
		}
		if delta := float64(r.CompGateSteps) * StepMinScore; delta > st.Gates.CompositeGateSub {
			st.Gates.CompositeGateSub = delta
		}
		st.Forbidden = st.Forbidden || r.Forbid
		tbl.Axes[key] = st
	}
}

func validateStockRules(rules []StockRule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		if strings.TrimSpace(r.Ticker) == "" || strings.TrimSpace(r.Ticker) != r.Ticker || seen[r.Ticker] || r.MinScoreSteps < 0 || r.MinScoreSteps > StockMaxMinScoreSteps || r.RVOLSteps < 0 || r.RVOLSteps > StockMaxRVOLSteps || r.CompGateSteps < 0 || r.CompGateSteps > StockMaxCompGateSteps || r.TrainN < 0 || r.TestN < 0 || math.IsNaN(r.BaseExp) || math.IsInf(r.BaseExp, 0) || math.IsNaN(r.TunedExp) || math.IsInf(r.TunedExp, 0) {
			return fmt.Errorf("invalid or duplicate stock research rule")
		}
		seen[r.Ticker] = true
	}
	return nil
}

// sameStockTighten — ужесточение/запрет правила не изменилось (замена
// идемпотентна: ночные пересчёты не должны спамить журнал одинаковым).
func (s *CellState) sameStockTighten(o *CellState) bool {
	if s == nil || o == nil {
		return s == o
	}
	return s.Forbidden == o.Forbidden && s.MinScoreSteps == o.MinScoreSteps &&
		s.RVOLSteps == o.RVOLSteps && s.Gates.CompositeGateSub == o.Gates.CompositeGateSub
}

// bareForbidAxis — чужая ось, являющаяся ГОЛЫМ запретом: без ступеней,
// без добавок лестницы и без живой статистики. Такой профиль оставляет
// только старый stock-tune (грид пишет ступени, бандит — статистику),
// поэтому при пересчёте она снимается как протухшая.
func bareForbidAxis(st *CellState) bool {
	if st == nil || !st.Forbidden || st.N != 0 {
		return false
	}
	if st.MinScoreSteps != 0 || st.RVOLSteps != 0 || st.TurnSteps != 0 || st.ExtraSteps != 0 {
		return false
	}
	return st.Gates == Thresholds{}
}

// stockTuneChangeDesc — человеческое описание замены правила (для журнала).
func stockTuneChangeDesc(old, next *CellState) string {
	if old == nil {
		if next.Forbidden {
			return "ЗАПРЕТ входов (стабильно отрицательное ожидание кандидатов)"
		}
		return fmt.Sprintf("новое правило: min-score %+.2f, rvol %+.2f, композит-гейт −%.2f",
			float64(next.MinScoreSteps)*StepMinScore, float64(next.RVOLSteps)*StepRVOL, next.Gates.CompositeGateSub)
	}
	var parts []string
	if old.Forbidden && !next.Forbidden {
		parts = append(parts, "запрет СНЯТ (свежий OOS не подтверждает)")
	}
	if old.MinScoreSteps != next.MinScoreSteps {
		parts = append(parts, fmt.Sprintf("min-score %+.2f", float64(next.MinScoreSteps)*StepMinScore))
	}
	if old.RVOLSteps != next.RVOLSteps {
		parts = append(parts, fmt.Sprintf("rvol %+.2f", float64(next.RVOLSteps)*StepRVOL))
	}
	if old.Gates.CompositeGateSub != next.Gates.CompositeGateSub {
		parts = append(parts, fmt.Sprintf("композит-гейт −%.2f", next.Gates.CompositeGateSub))
	}
	if !old.Forbidden && next.Forbidden {
		parts = append(parts, "ЗАПРЕТ входов (стабильно отрицательное ожидание кандидатов)")
	}
	if len(parts) == 0 {
		return "замена правила"
	}
	return strings.Join(parts, ", ")
}

// ─── вспомогательные ─────────────────────────────────────────────────────────

func sign(x float64) int {
	if x > 0 {
		return 1
	}
	if x < 0 {
		return -1
	}
	return 0
}

func medianF(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

func closes(cs []moex.Candle) []float64 {
	out := make([]float64, len(cs))
	for i, c := range cs {
		out[i] = c.Close
	}
	return out
}

func smaSeries(v []float64, n int) []float64 {
	out := make([]float64, len(v))
	if len(v) < n {
		return out
	}
	s := 0.0
	for i := 0; i < len(v); i++ {
		s += v[i]
		if i >= n {
			s -= v[i-n]
		}
		if i >= n-1 {
			out[i] = s / float64(n)
		}
	}
	return out
}

func avgRange(cs []moex.Candle) float64 {
	if len(cs) == 0 {
		return 0
	}
	s := 0.0
	for _, c := range cs {
		s += c.High - c.Low
	}
	return s / float64(len(cs))
}

func uniqueDays(pts []StockPoint) []string {
	seen := map[string]bool{}
	var out []string
	for _, pt := range pts {
		if !seen[pt.Day] {
			seen[pt.Day] = true
			out = append(out, pt.Day)
		}
	}
	sort.Strings(out)
	return out
}
