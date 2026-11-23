package main

// Файл swing_margin_cli.go — Фаза 8.5 аудита, шаг 3: ПРОВЕРКА ШОРТ-ЭДЖА под плату
// за перенос позиции (маржа). Референс фазы 8.4 показал: эдж пар 8.3 живёт в
// ШОРТАХ (лонги убыточны — win 42–45%), а шорт — это ЗАЁМ бумаги у брокера с
// ежедневной платой на занятый объём (необеспеченное кредитование). Бэктест эту
// плату не платил; здесь по шорт-сделкам референса (SimulateSeriesDirTradesFor,
// вход по открытию следующего дня) вычитается пер-сделочная плата
// fee = ставка × держание(торг. дни)/365 на notional и пересчитывается нетто
// expectancy (+ t, win, PF) и разница с бэктестом. Ставки: 12/18/25 % годовых
// (базовая проверка 18%, как в ТЗ). Артефакт: data/edge/edge-swing-margin.json;
// после отчёта программа завершается.

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tradertip/internal/edge"
	"tradertip/internal/execution"
)

// swingMarginPair — итог по одной паре: шорт-нетто до и после платы за перенос.
type swingMarginPair struct {
	Pair    string  `json:"pair"`    // «моментум/1440м/20д · шорты»
	N       int     `json:"n"`       // шорт-сделок
	HoldAvg float64 `json:"holdAvg"` // среднее держание, торговых дней
	HoldMed float64 `json:"holdMed"` // медианное держание
	Gross   float64 `json:"gross"`   // брутто-доходность, %/сделку (без издержек)
	Net     float64 `json:"net"`     // нетто после агрессивного круга 0.30%
	NetM12  float64 `json:"netM12"`  // нетто после маржи 12% годовых
	NetM18  float64 `json:"netM18"`  // нетто после маржи 18% годовых
	NetM25  float64 `json:"netM25"`  // нетто после маржи 25% годовых
	TM18    float64 `json:"tM18"`    // t-статистика NetM18
	PFM18   float64 `json:"pfM18"`   // profit factor после маржи 18%
	WinM18  float64 `json:"winM18"`  // доля положительных после маржи 18%, %
	Delta18 float64 `json:"delta18"` // цена маржи: NetM18 − Net (п.п.)
}

// swingMarginReport — отчёт фазы 8.5, шаг 3 (целиком в JSON для воспроизводимости).
type swingMarginReport struct {
	Date      string            `json:"date"`
	Days      int               `json:"days"`
	Top       int               `json:"top"`
	CostPct   float64           `json:"costPct"` // агрессивный круг, % цены
	StopPct   float64           `json:"stopPct"`
	TakeR     float64           `json:"takeR"`
	HoldDays  int               `json:"holdDays"`
	MarginsAN float64           `json:"marginAnnual"` // базовая годовая ставка маржи, доля
	Note      string            `json:"note"`
	Pairs     []swingMarginPair `json:"pairs"`
	// Агрегат по ВСЕМ шорт-сделкам трёх пар (это «шорт-эдж профиля»).
	AllN       int     `json:"allN"`
	AllHoldAvg float64 `json:"allHoldAvg"`
	AllNet     float64 `json:"allNet"`
	AllNetM18  float64 `json:"allNetM18"`
	AllDelta18 float64 `json:"allDelta18"`
}

// runSwingMarginCLI — запуск проверки шорт-эджа под маржу; программа завершается.
// Данные и точки — те же, что 8.3/8.4 (кэш 1440м), вход по открытию следующего дня.
func runSwingMarginCLI() {
	const (
		evalWindow = 400
		days       = 750 // окно 1440м (≈ 3 года), как 8.2/8.3
		topN       = 20
	)
	costAggr := edge.Costs(execution.Default()).AggressiveRoundTripPct() // 0.30
	horiz := []edge.TFLongHorizon{{Name: "20д", Days: 20}}
	cfg := edge.ExitCfg{StopPct: 0.08, TakeR: 2, HoldDays: 20} // конфигурация профиля 8.4

	cm, tks, err := readEdgeTFCache(1440, days, topN)
	if err != nil || len(cm) == 0 {
		log.Fatalf("[swing-margin] кэш 1440м: %v — сначала фаза 8.2 (--edge-tf-hist=750 --edge-tf=1440)", err)
	}
	log.Printf("[swing-margin] 1440м: бумаг %d (top-%d по обороту ₽), окно %d торговых дней", len(cm), topN, days)

	pts := map[string][]edge.TFLongPoint{}
	for _, tk := range tks {
		for _, p := range edge.CollectTFLong(edge.StockInput{Ticker: tk, Candles: cm[tk]}, 1440, evalWindow, horiz) {
			pts[p.Strat] = append(pts[p.Strat], p)
		}
	}
	pairs := []string{"моментум", "отскок-тренд", "композит"}

	rep := &swingMarginReport{
		Days: days, Top: topN, CostPct: costAggr, StopPct: cfg.StopPct, TakeR: cfg.TakeR,
		HoldDays: cfg.HoldDays, MarginsAN: 0.18,
		Note: "Шорт-сделки референса фазы 8.4 (вход по open D+1) с пер-сделочной платой за перенос " +
			"на занятый объём (маржа): fee = ставка × держание/365. Брутто-доходность без издержек; " +
			"net = брутто − 0.30% (агрессивный круг), NetM* = net − fee при ставке *%/год. " +
			"База обеих мер — notional (плечо 1).",
	}
	var all []edge.ExitTrade
	for _, s := range pairs {
		shorts := edge.SimulateSeriesDirTradesFor(cm, pts[s], cfg, costAggr, 0, -1, true)
		if len(shorts) == 0 {
			log.Fatalf("[swing-margin] пара %s: шорт-сделок нет", s)
		}
		all = append(all, shorts...)
		r := swingMarginPair{
			Pair:    s + "/1440м/20д · шорты",
			N:       len(shorts),
			HoldAvg: avgHold(shorts),
			HoldMed: medHold(shorts),
			Gross:   mean(shortsRets(shorts)),
			Net:     mean(shortsNets(shorts, costAggr)),
		}
		d12 := meanShortsMargin(shorts, costAggr, 0.12)
		d18 := meanShortsMargin(shorts, costAggr, 0.18)
		d25 := meanShortsMargin(shorts, costAggr, 0.25)
		r.NetM12, r.NetM18, r.NetM25 = d12, d18, d25
		r.TM18 = tOf(shortsNetsMargin(shorts, costAggr, 0.18))
		pf, wr, _ := pfWin(shortsNetsMargin(shorts, costAggr, 0.18))
		r.PFM18, r.WinM18 = pf, wr
		r.Delta18 = d18 - r.Net
		rep.Pairs = append(rep.Pairs, r)
		log.Printf("[swing-margin] %s: шорт-сделок %d, держание ср/мед %.1f/%.0f дн, нетто %+.3f%%, после 18%% %+.3f%%",
			s, len(shorts), r.HoldAvg, r.HoldMed, r.Net, r.NetM18)
	}
	rep.AllN = len(all)
	rep.AllHoldAvg = avgHold(all)
	rep.AllNet = meanShorts(all, costAggr)
	rep.AllNetM18 = meanShortsMargin(all, costAggr, 0.18)
	rep.AllDelta18 = rep.AllNetM18 - rep.AllNet

	md := renderSwingMarginMarkdown(rep)
	if err := saveSwingMargin("data/edge", rep); err != nil {
		log.Fatalf("[swing-margin] отчёт не сохранён: %v", err)
	}
	fmt.Println(md)
	log.Printf("[swing-margin] готово: data/edge/edge-swing-margin.json (шорт-сделок %d, нетто %+.3f%% → после 18%% %+.3f%%)",
		rep.AllN, rep.AllNet, rep.AllNetM18)
}

// renderSwingMarginMarkdown — человекочитаемый отчёт шага 3.
func renderSwingMarginMarkdown(rep *swingMarginReport) string {
	var b strings.Builder
	b.WriteString("# Свинг-профиль 1440м — шорт-эдж под плату за перенос (фаза 8.5, шаг 3)\n\n")
	fmt.Fprintf(&b, "Данные: кэш фазы 8.2 (1440м, %d торговых дней, top-%d по обороту ₽), точки — тот же CollectTFLong (окно 400, горизонт %dд). Конфигурация профиля: стоп %.0f%%, цель %.1fR, горизонт %d торговых дней, вход по открытию следующего дня. Издержки: агрессивный круг %.2f%% цены. Плата за перенос шорта: fee = ставка × держание/365 на занятый объём (плечо 1 — база совпадает с %%-доходностью цены).\n\n",
		rep.Days, rep.Top, rep.HoldDays, rep.StopPct*100, rep.TakeR, rep.HoldDays, rep.CostPct)
	b.WriteString("| Пара (шорты) | n | Держание ср/мед, дн | Брутто | Нетто (круг 0.30%) | Маржа 12% | Маржа 18% | Маржа 25% | t (18%) | PF (18%) | Win (18%) | Δ (18%) |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rep.Pairs {
		fmt.Fprintf(&b, "| %s | %d | %.1f / %.0f | %+.3f%% | %+.3f%% | %+.3f%% | **%+.3f%%** | %+.3f%% | %.1f | %.2f | %.0f%% | **%+.3f п.п.** |\n",
			r.Pair, r.N, r.HoldAvg, r.HoldMed, r.Gross, r.Net, r.NetM12, r.NetM18, r.NetM25,
			r.TM18, r.PFM18, r.WinM18, r.Delta18)
	}
	fmt.Fprintf(&b, "\n**Все шорт-сделки (%d): нетто %+.3f%% / сделка → с платой 18%% годовых %+.3f%%** (Δ %+.3f п.п., среднее держание %.1f торговых дней).\n\n", rep.AllN, rep.AllNet, rep.AllNetM18, rep.AllDelta18, rep.AllHoldAvg)
	// Вердикт: отрицательность после базовой ставки 18%.
	var v string
	if rep.AllNetM18 > 0 {
		v = "**ВЫВОД: шорт-эдж ПЕРЕЖИВАЕТ плату за перенос** — после 18% годовых шорт-нетто остаётся положительным (на горизонт 20д fee ≈ 18% × 20/365 ≈ 0.99 п.п.) "
	} else {
		v = "**ВЫВОД: шорт-эдж НЕ ПЕРЕЖИВАЕТ плату за перенос при 18%/год** (на максимальное держание 20д fee ≈ 0.99 п.п.; среднее держание меньше, но агрегат после маржи уже в минусе) "
	}
	v += "— бэктест плату за перенос шортов не платил; это главный риск фазы 8.5.\n"
	b.WriteString(v + "\n")
	b.WriteString(rep.Note + "\n")
	return b.String()
}

// saveSwingMargin — запись data/edge/edge-swing-margin.json (атомарно tmp+rename).
func saveSwingMargin(dir string, rep *swingMarginReport) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "edge-swing-margin.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "edge-swing-margin.json"))
}

// --- агрегаты по шорт-сделкам (локальные копии пер-пакетных хелперов) ---

func shortsRets(ts []edge.ExitTrade) []float64 {
	out := make([]float64, len(ts))
	for i, t := range ts {
		out[i] = t.Ret
	}
	return out
}

// shortsNets — нетто после агрессивного круга издержек (в % цены, как Ret).
func shortsNets(ts []edge.ExitTrade, roundTrip float64) []float64 {
	out := make([]float64, len(ts))
	for i, t := range ts {
		out[i] = t.Ret - roundTrip
	}
	return out
}

// shortsNetsMargin — нетто после издержек И платы за перенос шорта
// (fee = ставка годовых × держание/365 на notional, в %).
func shortsNetsMargin(ts []edge.ExitTrade, roundTrip, annual float64) []float64 {
	out := make([]float64, len(ts))
	for i, t := range ts {
		if t.EntryDay == "" || t.ExitDay == "" || t.CalendarDays < 0 {
			out[i] = math.NaN() // legacy records cannot establish borrow cost
			continue
		}
		fee := annual * float64(t.CalendarDays) / 365 * 100
		out[i] = t.Ret - roundTrip - fee
	}
	return out
}

func meanShorts(ts []edge.ExitTrade, roundTrip float64) float64 {
	return mean(shortsNets(ts, roundTrip))
}
func meanShortsMargin(ts []edge.ExitTrade, r, a float64) float64 {
	return mean(shortsNetsMargin(ts, r, a))
}

func avgHold(ts []edge.ExitTrade) float64 {
	if len(ts) == 0 {
		return 0
	}
	s := 0
	for _, t := range ts {
		s += t.Hold
	}
	return float64(s) / float64(len(ts))
}

func medHold(ts []edge.ExitTrade) float64 {
	if len(ts) == 0 {
		return 0
	}
	hs := make([]int, len(ts))
	for i, t := range ts {
		hs[i] = t.Hold
	}
	sort.Ints(hs)
	return float64(hs[len(hs)/2])
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// tOf — t-статистика среднего (mean/std × √n); n<2 → 0.
func tOf(xs []float64) float64 {
	n := len(xs)
	if n < 2 {
		return 0
	}
	m := mean(xs)
	v := 0.0
	for _, x := range xs {
		d := x - m
		v += d * d
	}
	std := math.Sqrt(v / float64(n-1))
	if std == 0 {
		return 0
	}
	return m / std * math.Sqrt(float64(n))
}

// pfWin — profit factor и доля положительных.
func pfWin(xs []float64) (pf, winRate float64, wins int) {
	sumWin, sumLoss := 0.0, 0.0
	for _, x := range xs {
		if x > 0 {
			sumWin += x
			wins++
		} else {
			sumLoss += -x
		}
	}
	if sumLoss > 0 {
		pf = sumWin / sumLoss
	}
	if len(xs) > 0 {
		winRate = float64(wins) / float64(len(xs)) * 100
	}
	return pf, winRate, wins
}
