// Файл stocktune.go — ИНДИВИДУАЛЬНАЯ самонастройка бумаг (14.10.2026, по
// запросу «автонастройка должна быть индивидуальной для каждой акции, а не
// группа из 50 параметров одинаково работающая для всех акций»).
//
// Два слоя:
//  1. Паспорт бумаги (StockProfile) — характер движения по её СВОИМ raw-барам:
//     ликвидность ленты, медианный дневной размах, трендовость (продолжаемость
//     часовых ходов) и возвратность (откаты к средней). Характер бумаги
//     («трендовая»/«пила»/«взвинченная»/«спокойная»/«средняя») — язык правил.
//  2. Пер-тикерная калибровка порогов (MineStockRules) — по СВОИМ кандидатам
//     входа бумаги (сырой форвард NET издержек): перебор ступеней min-score /
//     RVOL / композит-гейта; правило проходит только если ужесточение улучшает
//     OOS-ожидание на ОБОИХ непересекающихся тестовых окнах. Только
//     ужесточение (инвариант провайдера); ступени капнуты.
//
// Результат — data/tune/stock-tune.json; применение — оси «тикер X» контура 1
// (ApplyStockTune): индивидуальные пороги действуют ПОВЕРХ контекстных ячеек
// (аддитивно, с клампами) — бумага с «пильным» характером получает свой
// композит-гейт, с «разгонным» — свой RVOL, независимо от глобальных ячеек.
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
	Ticker        string  `json:"ticker"`
	Character     string  `json:"character"`
	MinScoreSteps int     `json:"minScoreSteps"`    // ×0.05
	RVOLSteps     int     `json:"rvolSteps"`        // ×0.10
	CompGateSteps int     `json:"compGateSteps"`    // ×0.05 (ужесточение порога)
	Forbid        bool    `json:"forbid,omitempty"` // запрет бумаги целиком (ось «тикер X»; 15.10.2026)
	TrainN        int     `json:"trainN"`
	TestN         int     `json:"testN"`
	BaseExp       float64 `json:"baseExp"`  // % на кандидата (тест-окна), база
	TunedExp      float64 `json:"tunedExp"` // % на кандидата (тест-окна), с правилом
	BuiltAt       string  `json:"builtAt,omitempty"`
}

// StockPoint — кандидат входа бумаги с сырым NET-форвардом (конвертация
// из backtest.DiagPoint в CLI, без цикла зависимостей).
type StockPoint struct {
	Day   string
	Score float64 // композит набора
	RVOL  float64
	Fwd   float64 // сырой результат горизонта, % (с издержками)
}

// stockRule — кандидат правила в переборе сетки (внутреннее).
type stockRule struct {
	rule     StockRule
	trainExp float64
}

// MineStockRules — пер-тикерная калибровка: для каждой бумаги перебор сетки
// ступеней (min-score × rvol × композит-гейт) на train (первые 70% дней),
// проверка на ДВУХ непересекающихся тестовых окнах; применяется только
// ужесточение с улучшением ожидания на обоих окнах и суммарно.
func MineStockRules(points map[string][]StockPoint, baseScore, baseRvol, baseGate float64, minTestN int) []StockRule {
	now := time.Now().Format("2006-01-02")
	var out []StockRule
	tickers := make([]string, 0, len(points))
	for tk := range points {
		tickers = append(tickers, tk)
	}
	sort.Strings(tickers)
	for _, tk := range tickers {
		pts := points[tk]
		if len(pts) < StockMinTrainN+minTestN {
			continue
		}
		sort.Slice(pts, func(i, j int) bool { return pts[i].Day < pts[j].Day })
		days := uniqueDays(pts)
		if len(days) < 8 {
			continue
		}
		cut := days[int(float64(len(days))*0.7)]
		var train, test []StockPoint
		for _, pt := range pts {
			if pt.Day < cut {
				train = append(train, pt)
			} else {
				test = append(test, pt)
			}
		}
		if len(train) < StockMinTrainN || len(test) < minTestN {
			continue
		}
		// Тестовые окна: половины дней теста (непересекающиеся).
		tdays := uniqueDays(test)
		mid := tdays[len(tdays)/2]
		var w1, w2 []StockPoint
		for _, pt := range test {
			if pt.Day < mid {
				w1 = append(w1, pt)
			} else {
				w2 = append(w2, pt)
			}
		}
		// Сетка ступеней: только ужесточение.
		pass := func(pts []StockPoint, ms, rv, cg int) ([]StockPoint, bool) {
			lo := baseScore + float64(ms)*StepMinScore
			rvMin := baseRvol + float64(rv)*StepRVOL
			gate := baseGate - float64(cg)*StepMinScore
			var keep []StockPoint
			for _, pt := range pts {
				if pt.Score < lo {
					continue
				}
				if rv > 0 && pt.RVOL < rvMin {
					continue
				}
				if cg > 0 && pt.Score <= gate {
					continue
				}
				keep = append(keep, pt)
			}
			return keep, len(keep) > 0
		}
		best := stockRule{rule: StockRule{Ticker: tk, BuiltAt: now}}
		bestExp := meanFwd(train)
		for ms := 0; ms <= StockMaxMinScoreSteps; ms++ {
			for rv := 0; rv <= StockMaxRVOLSteps; rv++ {
				for cg := 0; cg <= StockMaxCompGateSteps; cg++ {
					if ms == 0 && rv == 0 && cg == 0 {
						continue
					}
					tr, ok := pass(train, ms, rv, cg)
					if !ok || len(tr) < StockMinTrainN/2 {
						continue
					}
					if e := meanFwd(tr); e > bestExp+1e-9 {
						bestExp = e
						best = stockRule{rule: StockRule{Ticker: tk, MinScoreSteps: ms, RVOLSteps: rv, CompGateSteps: cg, TrainN: len(tr), BuiltAt: now}, trainExp: e}
					}
				}
			}
		}
		if best.rule.MinScoreSteps+best.rule.RVOLSteps+best.rule.CompGateSteps == 0 {
			// Ужесточение не улучшило train — бумага остаётся на базе. НОВОЕ
			// (15.10.2026, «максимизировать прибыль»): если при этом её кандидаты
			// УБЫТОЧНЫ на ОБОИХ тестовых окнах (стабильно, не шум) — правило
			// ЗАПРЕТА бумаги: для такой бумаги не существует порога входа с
			// положительным ожиданием, лучший способ не терять — не торговать.
			// Гейты: кандидатов в каждом окне ≥ minTestN/2 и ожидание < 0 на обоих.
			base1, base2 := meanFwd(w1), meanFwd(w2)
			n1, n2 := len(w1), len(w2)
			if base1 < 0 && base2 < 0 && n1 >= minTestN/2 && n2 >= minTestN/2 {
				out = append(out, StockRule{
					Ticker: tk, Forbid: true, BuiltAt: now,
					TestN:   n1 + n2,
					BaseExp: round2((base1*float64(n1) + base2*float64(n2)) / float64(n1+n2)),
				})
			}
			continue
		}
		// Проверка на двух тестовых окнах: настроенное лучше базы на обоих.
		base1, tun1 := meanFwd(w1), meanFwd(filterPass(w1, baseScore, baseRvol, baseGate, best.rule))
		base2, tun2 := meanFwd(w2), meanFwd(filterPass(w2, baseScore, baseRvol, baseGate, best.rule))
		nT := len(filterPass(test, baseScore, baseRvol, baseGate, best.rule))
		if nT < minTestN {
			continue
		}
		if tun1-base1 < StockMinImprove || tun2-base2 < StockMinImprove {
			continue
		}
		if (tun1-base1)+(tun2-base2) < StockMinImproveSum {
			continue
		}
		best.rule.TestN = nT
		best.rule.BaseExp = round2((base1*float64(len(w1)) + base2*float64(len(w2))) / float64(len(w1)+len(w2)))
		best.rule.TunedExp = round2((tun1*float64(len(filterPass(w1, baseScore, baseRvol, baseGate, best.rule))) + tun2*float64(len(filterPass(w2, baseScore, baseRvol, baseGate, best.rule)))) / float64(nT))
		out = append(out, best.rule)
	}
	return out
}

// filterPass — кандидаты, проходящие индивидуальное правило (для замера OOS).
func filterPass(pts []StockPoint, baseScore, baseRvol, baseGate float64, r StockRule) []StockPoint {
	lo := baseScore + float64(r.MinScoreSteps)*StepMinScore
	rvMin := baseRvol + float64(r.RVOLSteps)*StepRVOL
	gate := baseGate - float64(r.CompGateSteps)*StepMinScore
	var keep []StockPoint
	for _, pt := range pts {
		if pt.Score < lo || pt.RVOL < rvMin || pt.Score <= gate {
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
	return os.WriteFile(p, b, 0o644)
}

// LoadStockTune — чтение файла индивидуальных правил (nil, если файла нет).
func LoadStockTune(dataDir string) []StockRule {
	b, err := os.ReadFile(filepath.Join(dataDir, "tune", "stock-tune.json"))
	if err != nil {
		return nil
	}
	var doc struct {
		Schema string      `json:"schema"`
		Rules  []StockRule `json:"rules"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Schema != "stock-tune-v1" {
		return nil
	}
	return doc.Rules
}

// ApplyStockTune — записывает индивидуальные правила в оси «тикер X» живой
// таблицы. Семантика ЗАМЕНЫ (19.10.2026, ежедневное перестроение): ось,
// созданная самим stock-tune (метка StockSrc), заменяется новым правилом
// ЦЕЛИКОМ — включая снятие запрета, который свежий майнинг больше не
// оправдывает. Без этого запрет-«вампир» жил бы вечно: у запрещённой бумаги
// нет сделок, живой статистики для purge контура 1 не появляется никогда.
// Оси чужого происхождения (грид/бандит, без метки) по-прежнему только
// ужесточаются; голый запрет без ступеней и живой статистики считается
// наследием старого stock-tune и снимается вместе с набором правил.
// Возвращает число изменённых осей.
func (p *LiveProvider) ApplyStockTune(rules []StockRule, nowT time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	ts := nowT.Format(time.RFC3339)
	applied := 0
	managed := map[string]bool{}
	for _, r := range rules {
		managed[r.Ticker] = true
	}
	// Проход 1 — снятие осей, которых в новом наборе правил больше нет.
	for key, st := range p.tbl.Axes {
		if !strings.HasPrefix(key, "тикер ") {
			continue
		}
		if managed[strings.TrimPrefix(key, "тикер ")] {
			continue
		}
		if !st.StockSrc && !bareForbidAxis(st) {
			continue // чужая ось с содержимым (грид/бандит) — не трогаем
		}
		delete(p.tbl.Axes, key)
		p.tbl.Version++
		p.tbl.Updated = ts
		p.jrnl.log(JournalEntry{Ts: ts, Param: "индивидуальная настройка бумаги",
			Old: 1, New: 0, Cell: key,
			Reason: "правило снято: пересчёт stock-tune больше не требует ужесточения/запрета (OOS-оправдание отсутствует)",
			Source: "stock-tune", Status: "applied"})
		applied++
	}
	// Проход 2 — применение новых правил.
	for _, r := range rules {
		key := "тикер " + r.Ticker
		next := &CellState{
			MinScoreSteps: r.MinScoreSteps,
			RVOLSteps:     r.RVOLSteps,
			Forbidden:     r.Forbid,
			StockSrc:      true,
		}
		next.Gates.CompositeGateSub = float64(r.CompGateSteps) * StepMinScore
		st := p.tbl.Axes[key]
		if st != nil && !st.StockSrc {
			// Чужая ось (грид/бандит): только ужесточение против стоящих ступеней.
			changed := ""
			if r.Forbid && !st.Forbidden {
				st.Forbidden = true
				changed = "ЗАПРЕТ входов (стабильно отрицательное ожидание кандидатов)"
			}
			if !r.Forbid {
				if r.MinScoreSteps > st.MinScoreSteps {
					st.MinScoreSteps = r.MinScoreSteps
					changed += fmt.Sprintf("min-score %+.2f", float64(r.MinScoreSteps)*StepMinScore)
				}
				if r.RVOLSteps > st.RVOLSteps {
					st.RVOLSteps = r.RVOLSteps
					changed += fmt.Sprintf("rvol %+.2f", float64(r.RVOLSteps)*StepRVOL)
				}
				if cs := float64(r.CompGateSteps) * StepMinScore; cs > st.Gates.CompositeGateSub+1e-9 {
					st.Gates.CompositeGateSub = cs
					changed += fmt.Sprintf("композит-гейт −%.2f", cs)
				}
			}
			if changed == "" {
				continue
			}
			st.LastChange = ts
			p.tbl.Axes[key] = st
			p.jrnl.log(JournalEntry{Ts: ts, Param: "индивидуальная настройка бумаги",
				New: 1, Cell: key,
				Reason: fmt.Sprintf("паспорт: %s (OOS %+.2f%% → %+.2f%%, тест n=%d): %s", r.Character, r.BaseExp, r.TunedExp, r.TestN, changed),
				Source: "stock-tune", Status: "applied"})
			applied++
			continue
		}
		// Своя ось (метка StockSrc) или отсутствует — полная замена состояния.
		if st != nil && st.sameStockTighten(next) {
			continue // правило не изменилось — журнал и версию не трогаем
		}
		changed := stockTuneChangeDesc(st, next)
		next.LastChange = ts
		p.tbl.Axes[key] = next
		p.jrnl.log(JournalEntry{Ts: ts, Param: "индивидуальная настройка бумаги",
			New: 1, Cell: key,
			Reason: fmt.Sprintf("паспорт: %s (OOS %+.2f%% → %+.2f%%, тест n=%d): %s", r.Character, r.BaseExp, r.TunedExp, r.TestN, changed),
			Source: "stock-tune", Status: "applied"})
		applied++
	}
	if applied > 0 {
		p.tbl.Version++
		p.saveLocked()
	}
	return applied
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
