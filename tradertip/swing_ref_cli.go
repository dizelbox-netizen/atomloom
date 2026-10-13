package main

// Файл swing_ref_cli.go — Фаза 8.4 аудита, шаг 3: РЕФЕРЕНСНЫЙ ТАЙМИНГ входа
// свинг-профиля 1440м. В 8.3 вход симулировался по ЗАКРЫТИЮ сигнального бара
// (допущение «сигнал посчитан и исполнен в этот же день»). На дневном ТФ это
// не так: дневной бар закрывается вечером (18:45/23:50 МСК), сигнал по его
// закрытию формируется ПОСЛЕ торгов, значит реальная позиция открывается
// только на следующей сессии — по цене ОТКРЫТИЯ следующего бара. Этот CLI гонит
// три живые пары 8.3 (моментум/отскок-тренд/композит на 20д, стоп 8% + цель 2R)
// ДВАЖДЫ: по методике 8.3 (вход по close) и по реальному таймингу (вход по open
// следующего бара, SimulateSeriesOpenNext). Разница net-ожиданий — «цена
// допущения» (гэпы D→D+1), выводится отдельной строкой. Дисциплина, издержки и
// данные — те же, что 8.3 (кэш data/cache/edge-tf/1440, топ-20 по обороту ₽,
// агрессивный круг 0.30%, пассивный вход полспреда 0.15%). Артефакт:
// data/edge/edge-swing-ref.json; входы сети НЕ используются — пары 8.2
// заморожены. Программа после отчёта завершается.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/edge"
	"tradertip/internal/execution"
)

// swingRefPair — одна живая пара 8.3 под конфигурацией профиля (стоп 8%, цель
// 2R, горизонт 20 торговых дней) в двух таймингах входа: по методике 8.3
// (закрытие сигнального бара) и по реальному (открытие следующего дня).
type swingRefPair struct {
	Pair    string  `json:"pair"`    // «моментум/1440м/20д»
	N       int     `json:"n"`       // сделок (одинаково для обоих таймингов, если данные целы)
	Net83   float64 `json:"net83"`   // 8.3: вход по закрытию сигнального бара, % на сделку net
	T83     float64 `json:"t83"`     // t-статистика 8.3
	PF83    float64 `json:"pf83"`    // profit factor 8.3
	Win83   float64 `json:"win83"`   // доля положительных 8.3, %
	NetReal float64 `json:"netReal"` // реальный тайминг: вход по открытию следующего дня
	TReal   float64 `json:"tReal"`
	PFReal  float64 `json:"pfReal"`
	WinReal float64 `json:"winReal"`
	ByStop  int     `json:"byStop"` // выходы по причинам (реальный тайминг)
	ByTake  int     `json:"byTake"`
	ByHor   int     `json:"byHorizon"`
	Delta   float64 `json:"delta"`   // цена допущения: netReal − net83
	PsvRate float64 `json:"psvRate"` // доля исполнения пассивных лимиток (0.15%), методика 8.3
	PsvNet  float64 `json:"psvNet"`  // нетто пассивного входа по ИСПОЛНИВШИМСЯ, %/сделку
	// Шаг 4: эталон сравнения для ЛОНГОВОЙ корзины профиля — 8.3 считала пары по
	// обеим сторонам (лонги+шорты), а свинг-профиль торгует только лонги, поэтому
	// честнее сравнивать с 8.3 на ОДНИХ лонгах (dir=+1).
	LongN       int     `json:"longN"`
	LongNet83   float64 `json:"longNet83"`   // 8.3: вход по close, лонги
	LongWin83   float64 `json:"longWin83"`   // доля положительных лонгов 8.3, %
	LongNetReal float64 `json:"longNetReal"` // реальный тайминг, лонги
	LongWinReal float64 `json:"longWinReal"`
}

// swingRefReport — итоговый отчёт шага 3 (целиком в один JSON для воспроизводимости).
type swingRefReport struct {
	Date    string         `json:"date"`
	Days    int            `json:"days"`
	Top     int            `json:"top"`
	CostAgg float64        `json:"costAggressivePct"`
	CostPsv float64        `json:"costPassivePct"`
	StopPct float64        `json:"stopPct"`
	TakeR   float64        `json:"takeR"`
	Hold    int            `json:"holdDays"`
	Note    string         `json:"note"`
	Pairs   []swingRefPair `json:"pairs"`
	Mean    float64        `json:"meanDeltaPct"` // средняя цена допущения по живым парам
}

// runSwingRefCLI — запуск замера тайминга; программа завершается. Кэш 8.2/8.3
// переиспользуется, точки — тот же CollectTFLong (окно 400, горизонт 20д),
// сеть не вызывается.
func runSwingRefCLI() {
	const (
		evalWindow = 400
		days       = 750 // окно 1440м из 8.2/8.3 (≈ 3 года)
		topN       = 20
	)
	costAggr := edge.Costs(execution.Default()).AggressiveRoundTripPct() // 0.30
	const costPsv = 0.15                                                 // полспреда, вход лимиткой (как 8.3)

	horiz := []edge.TFLongHorizon{{Name: "20д", Days: 20}}
	cfg := edge.ExitCfg{StopPct: 0.08, TakeR: 2, HoldDays: 20} // конфигурация профиля 8.4

	cm, tks, err := readEdgeTFCache(1440, days, topN)
	if err != nil {
		log.Fatalf("[swing-ref] кэш 1440м: %v — сначала фаза 8.2 (--edge-tf-hist=750 --edge-tf=1440)", err)
	}
	if len(cm) == 0 {
		log.Fatalf("[swing-ref] пустой кэш 1440м — сначала фаза 8.2 (--edge-tf-hist=750 --edge-tf=1440)")
	}
	log.Printf("[swing-ref] 1440м: бумаг %d (top-%d по обороту ₽), окно %d торговых дней", len(cm), topN, days)

	// Точки срабатываний трёх живых пар 8.3 — тем же CollectTFLong (окно 400).
	pts := map[string][]edge.TFLongPoint{}
	for _, tk := range tks {
		for _, p := range edge.CollectTFLong(edge.StockInput{Ticker: tk, Candles: cm[tk]}, 1440, evalWindow, horiz) {
			pts[p.Strat] = append(pts[p.Strat], p)
		}
	}
	pairs := []string{"моментум", "отскок-тренд", "композит"}

	rep := &swingRefReport{
		Days: days, Top: topN, CostAgg: costAggr, CostPsv: costPsv,
		StopPct: cfg.StopPct, TakeR: cfg.TakeR, Hold: cfg.HoldDays,
		Note: "Цена допущения 8.3: вход по закрытию сигнального бара против реального входа по открытию следующего торгового дня (гэпы D→D+1). Пассив — модель 8.3 (лимитка по закрытию, исполнение при касании на следующем баре).",
	}
	sum := 0.0
	for _, s := range pairs {
		c := cfg
		c.Name = s + " 8%/2R/20д"
		pp := pts[s]
		if len(pp) == 0 {
			log.Fatalf("[swing-ref] пара %s: точек нет — входы 8.2 не воспроизведены", s)
		}
		log.Printf("[swing-ref] %s: точек %d — симуляция в двух таймингах", s, len(pp))
		old := edge.SimulateSeriesFor(cm, pp, c, costAggr, costPsv)
		nw := edge.SimulateSeriesOpenNextFor(cm, pp, c, costAggr, costPsv)
		lOld := edge.SimulateSeriesDirFor(cm, pp, c, costAggr, costPsv, 1)
		lNw := edge.SimulateSeriesDirOpenNextFor(cm, pp, c, costAggr, costPsv, 1)
		filled, rate, ps := edge.SimulatePassiveFillFor(cm, pp, c, costPsv)
		if old.N != nw.N {
			log.Printf("[swing-ref] ВНИМАНИЕ %s: n расходится 8.3=%d реальный=%d (битые бары)", s, old.N, nw.N)
		}
		r := swingRefPair{
			Pair:  s + "/1440м/20д",
			N:     nw.N,
			Net83: old.MeanNet, T83: old.TNet, PF83: old.PF, Win83: old.WinRate,
			NetReal: nw.MeanNet, TReal: nw.TNet, PFReal: nw.PF, WinReal: nw.WinRate,
			ByStop: nw.ByStop, ByTake: nw.ByTake, ByHor: nw.ByHor,
			Delta:       nw.MeanNet - old.MeanNet,
			PsvRate:     rate,
			PsvNet:      ps.MeanNet,
			LongN:       lNw.N,
			LongNet83:   lOld.MeanNet,
			LongWin83:   lOld.WinRate,
			LongNetReal: lNw.MeanNet,
			LongWinReal: lNw.WinRate,
		}
		if filled == 0 {
			log.Printf("[swing-ref] ВНИМАНИЕ %s: ни одна пассивная лимитка не исполнилась", s)
		}
		rep.Pairs = append(rep.Pairs, r)
		sum += r.Delta
	}
	rep.Mean = sum / float64(len(rep.Pairs))

	md := renderSwingRefMarkdown(rep)
	if err := saveSwingRef("data/edge", rep); err != nil {
		log.Fatalf("[swing-ref] отчёт не сохранён: %v", err)
	}
	fmt.Println(md)
	log.Printf("[swing-ref] готово: data/edge/edge-swing-ref.json (пар %d, средняя цена допущения %+.3f п.п./сделку)", len(rep.Pairs), rep.Mean)
}

// renderSwingRefMarkdown — человекочитаемый отчёт шага 3 (сравнение таймингов).
func renderSwingRefMarkdown(rep *swingRefReport) string {
	var b strings.Builder
	b.WriteString("# Свинг-профиль 1440м — референсный тайминг входа (фаза 8.4, шаг 3)\n\n")
	fmt.Fprintf(&b, "Данные: кэш фазы 8.2 (1440м, %d торговых дней, top-%d по обороту ₽), точки — тот же CollectTFLong (окно 400, горизонт 20д). Конфигурация профиля: стоп %.0f%%, цель %.1fR, горизонт %d торговых дней. Издержки: агрессивный круг %.2f%%, пассивный вход %.2f%%.\n\n",
		rep.Days, rep.Top, rep.StopPct*100, rep.TakeR, rep.Hold, rep.CostAgg, rep.CostPsv)
	b.WriteString("| Пара | n | 8.3: вход по close | Реальный: вход по open D+1 | Δ цена допущения | t (реал.) | PF (реал.) | Win (реал.) | Лонги: 8.3 | Лонги: реал. | Лимитки: доля / нетто |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rep.Pairs {
		fmt.Fprintf(&b, "| %s | %d | %+.3f%% (t=%.1f, PF %.2f, win %.0f%%) | %+.3f%% (t=%.1f, PF %.2f, win %.0f%%) | **%+.3f п.п.** | %.1f | %.2f | %.0f%% | %+.3f%% (win %.0f%%) | %+.3f%% (win %.0f%%) | %.0f%% / %+.3f%% |\n",
			r.Pair, r.N, r.Net83, r.T83, r.PF83, r.Win83,
			r.NetReal, r.TReal, r.PFReal, r.WinReal,
			r.Delta, r.TReal, r.PFReal, r.WinReal,
			r.LongNet83, r.LongWin83, r.LongNetReal, r.LongWinReal,
			r.PsvRate*100, r.PsvNet)
	}
	fmt.Fprintf(&b, "\n**Средняя цена допущения по всем живым парам: %+.3f п.п. на сделку net** (8.3 не платила гэпы закрытие→открытие следующего дня; реальная позиция входит по open D+1).\n\n", rep.Mean)
	b.WriteString("Выходы по причинам (реальный тайминг): *")
	for i, r := range rep.Pairs {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s — стоп %d, цель %d, горизонт %d", r.Pair, r.ByStop, r.ByTake, r.ByHor)
	}
	b.WriteString("* — стоп/цель по закрытию следующего торгового дня от цены входа (вход на открытии учитывается).\n")
	b.WriteString(rep.Note + "\n")
	return b.String()
}

// saveSwingRef — запись data/edge/edge-swing-ref.json (атомарно tmp+rename).
func saveSwingRef(dir string, rep *swingRefReport) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "edge-swing-ref.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "edge-swing-ref.json"))
}
