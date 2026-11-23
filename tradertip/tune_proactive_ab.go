package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

// A/B-бэктест проактивного контура (ТЗ Часть C; шаг 4 «Порядка работы»: B1+B2
// на статических правилах → прогон A/B → при отсутствии преимущества B над A
// хотя бы на 2 разных окнах — СТОП до написания B3–B5).
// Запуск: tradertip --proactive-ab[=30] [--proactive-ab-top=12]

// abWin — окно A/B-сравнения.
type abWin struct {
	Start, End string
	A, B       abRun
}

type abRun struct {
	Trades      int
	PnL         float64
	Expect      float64 // ₽/сделку
	PF          float64
	MaxDD       float64
	Approved    int
	Rejected    int
	RejPL       float64 // контрфактический P/L отклонённых, ₽
	RejExpect   float64 // средний результат по измеренным сценариям, ₽
	RejWins     int
	RejMeasured int
	Reasons     map[string]int
	// Сплит по размеру контура: Full — входы полным размером (контур доверяет),
	// Soft — входы с множителем < 1 (вне веток / пробой / ИИ против / суженный).
	FullN, SoftN   int
	FullPL, SoftPL float64
}

// proactiveCfgForAB — конфиг контура: дефолты + переопределения из
// data/tune/proactive.json; реестр изолирован (A/B не пишет в production).
func proactiveCfgForAB() (proactive.Cfg, error) {
	settings, err := proactive.LoadSettings(filepath.Join("data", "tune", "proactive.json"), false)
	if err != nil {
		return proactive.Cfg{}, err
	}
	cfg := settings.Config
	cfg.Enabled = true // comparison arm B explicitly enables the same controller
	cfg.RegistryPath = ""
	return cfg, nil
}

// runProactiveABCLI — прогон A/B по walk-forward окнам и вердикт по ТЗ Часть C.
// abLoadStocks — универсум A/B-прогонов: тикеры config.json, агрегация raw
// минуток в 5-м бары, отбор по обороту ₽,.lot из figi_cache; опционально
// предрасчёт ИИ-сигналов по минуткам.
func abLoadStocks(days, top int, ai *aistrat.AIStrategy) []backtest.BasketStock {
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		log.Fatalf("[proactive-ab] config.json не читается или пуст")
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join("data", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}
	type loaded struct {
		ticker  string
		lot     int
		candles []moex.Candle
		volume  float64
	}
	var uni []loaded
	for _, s := range stocks {
		minutes := parseRawMinutes(s.Ticker, days+3)
		candles := aggregate5mBars(minutes)
		if len(candles) < 500 {
			continue
		}
		// Отбор по ОБОРОТУ (₽), а не по числу акций: иначе в топ попадают
		// копеечные бумаги с ценой 0.05 ₽ (TGKA/FEES).
		vol := 0.0
		for _, c := range candles {
			vol += float64(c.Volume) * c.Close
		}
		uni = append(uni, loaded{s.Ticker, lots[s.Ticker], candles, vol})
	}
	if len(uni) == 0 {
		log.Fatalf("[proactive-ab] нет данных raw за %d дней", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		st := backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, WarmupBars: 240}
		if ai != nil {
			st.AI = aiSignalsFromMinutes(ai, u.ticker, parseRawMinutes(u.ticker, days+3), u.candles)
		}
		bsp = append(bsp, st)
	}
	return bsp
}

func runProactiveABCLI(days, top int, ai *aistrat.AIStrategy) {
	if err := requireBasketResearchDeclaration(); err != nil {
		fmt.Println(err)
		return
	}
	cfgB, err := proactiveCfgForAB()
	if err != nil {
		log.Printf("[proactive-ab] settings require review; experiment was not started: %v", err)
		return
	}
	bsp := abLoadStocks(days, top, ai)
	// Окна: 12+5 со сдвигом 5 — минимум 3 РАЗНЫХ окна на доступной истории
	// (критерий шага 4: преимущество минимум на 2 окнах).
	dayList, _ := optTimeline(bsp)
	wins := wfWindows(dayList, 12, 5, 5, 3)
	if len(wins) == 0 {
		log.Fatalf("[proactive-ab] данных мало даже для одного окна")
	}
	base := gridParamsOf(gridBaseCombo())
	cfgC := cfgB
	cfgC.MCSim = 1000 // рог C = B5 Монте-Карло при входе (вклад B5 = C против B)
	type cWin struct {
		Start, End   string
		B, C         abRun
		MCRun, MCRej int
		MCAvgP       float64
	}
	var rowsC []cWin
	var rows []abWin
	for _, f := range wins {
		sl := optCombinedSlice(bsp, f, 240)
		if len(sl) == 0 {
			continue
		}
		ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
		// Прогон A: без контура.
		pa := base
		pa.Signals = precomputeBasketResearchSignals(ind, sl, pa)
		ra := runBasketExperiment(ind, sl, pa)
		// Прогон B: те же стратегии + контур.
		pb := base
		pb.Proactive = new(proactive.Cfg)
		*pb.Proactive = cfgB
		pb.Signals = precomputeBasketResearchSignals(ind, sl, pb)
		rb := runBasketExperiment(ind, sl, pb)
		// Прогон C (шаг 5): контур + Монте-Карло при входе.
		pc := base
		pc.Proactive = new(proactive.Cfg)
		*pc.Proactive = cfgC
		pc.Signals = pb.Signals
		rc := runBasketExperiment(ind, sl, pc)
		rows = append(rows, abWin{
			Start: f.OptStart, End: f.ValEnd,
			A: abRunOf(ra), B: abRunOf(rb),
		})
		cw := cWin{Start: f.OptStart, End: f.ValEnd, B: abRunOf(rb), C: abRunOf(rc)}
		if st := rc.Proactive; st != nil && st.MCRun > 0 {
			cw.MCRun, cw.MCRej = st.MCRun, st.MCRejected
			cw.MCAvgP = st.MCPStopSum / float64(st.MCRun)
		}
		rowsC = append(rowsC, cw)
	}
	printABReport(rows)
	if len(rowsC) > 0 {
		fmt.Println("== Вклад B5 (Монте-Карло при входе): B — контур, C — контур + MC ==")
		for i, w := range rowsC {
			fmt.Printf("Окно %d: %s … %s\n", i+1, w.Start, w.End)
			fmt.Printf("  B: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
				w.B.Trades, w.B.PnL, w.B.Expect, w.B.PF, w.B.MaxDD*100)
			fmt.Printf("  C: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
				w.C.Trades, w.C.PnL, w.C.Expect, w.C.PF, w.C.MaxDD*100)
			fmt.Printf("  MC: оценено %d, отклонено %d, средний P(стоп) %.2f\n",
				w.MCRun, w.MCRej, w.MCAvgP)
		}
	}
	saveABReport(rows, cfgB)
	verdictAB(rows, cfgB.SoftMode)
}

func abRunOf(r *backtest.BasketResult) abRun {
	out := abRun{Trades: r.Full.Trades, PF: r.Full.ProfitFactor, MaxDD: r.Full.MaxDrawdown}
	out.PnL = r.Full.Capital - gridPortfolio
	if r.Full.Trades > 0 {
		out.Expect = out.PnL / float64(r.Full.Trades)
	}
	if r.Proactive != nil {
		out.Approved = r.Proactive.Approved
		out.Rejected = r.Proactive.Rejected
		out.RejPL = r.Proactive.RejectedPL
		out.RejWins = r.Proactive.RejectedWins
		out.Reasons = r.Proactive.Reasons
		out.FullN, out.SoftN = r.Proactive.FullN, r.Proactive.SoftN
		out.FullPL, out.SoftPL = r.Proactive.FullPL, r.Proactive.SoftPL
	}
	if r.RejectedOutcomes != nil && r.RejectedOutcomes.Plan.Resolved > 0 {
		out.RejMeasured = r.RejectedOutcomes.Plan.Resolved
		out.RejExpect = r.RejectedOutcomes.Plan.NetRub / float64(out.RejMeasured)
	}
	return out
}

func printABReport(rows []abWin) {
	fmt.Println("== A/B-бэктест проактивного контура (A — без контура, B — с контуром) ==")
	for i, w := range rows {
		fmt.Printf("Окно %d: %s … %s\n", i+1, w.Start, w.End)
		fmt.Printf("  A: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
			w.A.Trades, w.A.PnL, w.A.Expect, w.A.PF, w.A.MaxDD*100)
		fmt.Printf("  B: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
			w.B.Trades, w.B.PnL, w.B.Expect, w.B.PF, w.B.MaxDD*100)
		fmt.Printf("  B: разрешено %d, отклонено %d, измеренных сценариев %d\n", w.B.Approved, w.B.Rejected, w.B.RejMeasured)
		if w.B.RejMeasured > 0 {
			fmt.Printf("  B: сценарии отказа %+.0f ₽, в среднем %+.0f ₽, прибыльных %d\n", w.B.RejPL, w.B.RejExpect, w.B.RejWins)
		}
		if w.B.FullN > 0 || w.B.SoftN > 0 {
			fe, se := 0.0, 0.0
			if w.B.FullN > 0 {
				fe = w.B.FullPL / float64(w.B.FullN)
			}
			if w.B.SoftN > 0 {
				se = w.B.SoftPL / float64(w.B.SoftN)
			}
			fmt.Printf("      размер: полным %d (%+.0f ₽/сд), урезанным %d (%+.0f ₽/сд)\n",
				w.B.FullN, fe, w.B.SoftN, se)
		}
		keys := make([]string, 0, len(w.B.Reasons))
		for k := range w.B.Reasons {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("      − %s: %d\n", k, w.B.Reasons[k])
		}
	}
}

func saveABReport(rows []abWin, cfg proactive.Cfg) {
	type repFile struct {
		Wins []abWin       `json:"windows"`
		Cfg  proactive.Cfg `json:"config"`
	}
	os.MkdirAll("data/tune", 0o755)
	b, _ := json.MarshalIndent(repFile{rows, cfg}, "", " ")
	_ = os.WriteFile(filepath.Join("data", "tune", "proactive-ab.json"), b, 0o644)
}

// verdictAB — критерий полезности контура (ТЗ Часть C, шаг 4). Гейт шага 4:
// B лучше A по ожиданию на сделку минимум на 2 окнах. Часть C для мягкого
// режима: селекционных отказов почти нет (только структурные окна/бюджет),
// поэтому вместо «отклонённые хуже одобренных» проверяем, что контур урезает
// размер именно худшим сделкам — ожидание полноразмерных входов не ниже
// ожидания урезанных (в окнах, где обе выборки ≥ 5 сделок). Если полноразмерных
// входов нигде нет — контур работает троттлингом, дискриминация не доказана.
func verdictAB(rows []abWin, soft bool) {
	better := 0
	for _, w := range rows {
		if w.B.Expect > w.A.Expect {
			better++
		}
	}
	// Жёсткий режим: «контрфактические сделки, которые контур отклонил, в сумме
	// дали бы хуже, чем одобренные» (ТЗ Часть C).
	rejWorse := true
	anyRej := false
	for _, w := range rows {
		if w.B.Rejected == 0 {
			continue
		}
		anyRej = true
		if w.B.RejExpect >= w.B.Expect {
			rejWorse = false
		}
	}
	// Мягкий режим: дискриминация размера.
	discOK, discChecked := true, 0
	for _, w := range rows {
		if w.B.FullN >= 5 && w.B.SoftN >= 5 {
			discChecked++
			if w.B.FullPL/float64(w.B.FullN) < w.B.SoftPL/float64(w.B.SoftN) {
				discOK = false
			}
		}
	}
	fmt.Println("== Вердикт ==")
	// Гейт шага 4 (ТЗ «Порядок работы»): B лучше A по ожиданию минимум на 2 окнах.
	gate := better >= 2
	fmt.Printf("Гейт шага 4: B лучше A на %d/%d окнах — %v\n", better, len(rows), map[bool]string{true: "ПРОЙДЕН", false: "НЕ ПРОЙДЕН"}[gate])
	// Информационно (Часть C): селекционные отказы (жёсткий режим) и
	// дискриминация размера (мягкий режим).
	if anyRej {
		fmt.Printf("Часть C, жёсткий режим: отклонённые хуже разрешённых: %v\n", rejWorse)
	}
	if discChecked > 0 {
		fmt.Printf("Часть C, мягкий режим: урезанные хуже полноразмерных: %v (окон с выборкой: %d)\n", discOK, discChecked)
	} else if soft {
		fmt.Println("Часть C, мягкий режим: полноразмерных входов нет — контур работает троттлингом, дискриминация не доказана")
	}
	if gate {
		fmt.Println("ПРОДОЛЖАЕМ по «Порядку работы» — следующий шаг: B5 (Монте-Карло при входе) и его вклад в A/B.")
	} else {
		fmt.Println("СТОП по ТЗ (шаг 4): B не лучше A хотя бы на 2 окнах — B3–B5 не писать.")
	}
}
