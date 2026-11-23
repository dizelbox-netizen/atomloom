package model

import (
	"fmt"
	"math"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func mkWin(ticker string) trades.Trade {
	return syntheticModelDecision(trades.Trade{ID: "win-" + ticker, Ticker: ticker, ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 105,
		EntryTime: "2026-09-03T10:00:00+03:00", Ind: indVector(0.5), EntryStrats: stratVector(0.5), PnL: 1000, PnLPct: 5, Win: true,
		ExitTime: "2026-09-03T12:00:00+03:00", Regime: "тренд"})
}
func mkLoss(ticker string) trades.Trade {
	return syntheticModelDecision(trades.Trade{ID: "loss-" + ticker, Ticker: ticker, ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 97,
		EntryTime: "2026-09-04T10:00:00+03:00", Ind: indVector(0.5), EntryStrats: stratVector(0.5), PnL: -600, PnLPct: -3, Win: false,
		ExitTime: "2026-09-04T12:00:00+03:00", Regime: "боковик"})
}

func TestStatsEVAndBias(t *testing.T) {
	st := NewStats()
	// Поначалу данных нет — win rate 0.5, EV 0.
	if wr := st.WinRate("SBER"); wr != 0.5 {
		t.Fatalf("без данных win rate=0.5, got %.2f", wr)
	}
	st.Learn(mkWin("SBER"))  // +5%
	st.Learn(mkWin("SBER"))  // +5%
	st.Learn(mkLoss("SBER")) // -3%
	tick, glob := st.EV("SBER")
	// wr=2/3; ev = 2/3*5 + 1/3*(-3) = 3.33 -1 = 2.33 п.п.
	if math.Abs(tick-2.333) > 0.01 {
		t.Fatalf("SBER EV = %.2f, ожидали ~2.33", tick)
	}
	if glob != tick {
		t.Fatalf("единственный тикер → глобальный EV=%.2f должен совпадать", glob)
	}
	// Положительный опыт → положительное смещение.
	if b := st.Bias("SBER"); b <= 0 {
		t.Fatalf("положительный опыт даёт положительное смещение, got %.2f", b)
	}
}

// TestBiasIgnoresDistortedExit — сделки с искажённым ошибками брокера выходом
// (ExitDistorted) не должны портить «честный» EV и отрицательное смещение по тикеру:
// негативный опыт должен отражать реально убыточные входы, а не невозможность вовремя
// закрыть позицию из-за 30034/30079.
func TestBiasIgnoresDistortedExit(t *testing.T) {
	st := NewStats()
	// Единственный опыт по тикеру — крупный убыток, но его выход искажён брокером:
	// трейд не должен формировать негативное смещение (чистой истории нет → EV 0 → bias 0).
	loss := mkLoss("SBERP") // -3%
	loss.ExitDistorted = true
	st.Learn(loss)
	if b := st.Bias("SBERP"); b != 0 {
		t.Fatalf("искажённый брокером выход не должен давать негативного смещения, got %.2f", b)
	}
	// При этом в ПОЛНОЙ статистике сделка остаётся (для отображения/accuracy).
	if _, glob := st.EV("SBERP"); glob == 0 {
		t.Fatalf("полная статистика должна сохранить искажённую сделку")
	}
	// Добавляем честный выигрыш — теперь чистая история есть и она положительна.
	st.Learn(mkWin("SBERP")) // +5%
	if b := st.Bias("SBERP"); b <= 0 {
		t.Fatalf("после честного выигрыша смещение должно стать положительным, got %.2f", b)
	}
	// Честный проигрыш по тикеру должен утяжелять bias вниз (это уже реально убыточный вход).
	st2 := NewStats()
	st2.Learn(mkLoss("GAZP")) // -3% (честный стоп)
	if b := st2.Bias("GAZP"); b >= 0 {
		t.Fatalf("честный убыточный вход должен давать отрицательное смещение, got %.2f", b)
	}
}

func TestMLPLearnable(t *testing.T) {
	// Линейно разделимые данные: признак 0>0 → метка 1, иначе 0.
	net := newMLP()
	// Пустой признак по модулю мал — сеть должна выучить знак x[0].
	xs := []float64{-0.9, -0.6, -0.3, 0.2, 0.5, 0.8}
	for epoch := 0; epoch < 400; epoch++ {
		for _, x := range xs {
			var v [NIn]float64
			v[0] = x
			label := 0.0
			if x > 0 {
				label = 1
			}
			net.trainOne(v, label, 0.2)
		}
	}
	var v1, v2 [NIn]float64
	v1[0] = 0.9
	v2[0] = -0.9
	if p := net.predict(v1); p < 0.75 {
		t.Fatalf("положительный признак должен давать высокую вероятность, got %.3f", p)
	}
	if p := net.predict(v2); p > 0.25 {
		t.Fatalf("отрицательный признак должен давать низкую вероятность, got %.3f", p)
	}
}

func TestAnalyzerBiasAndRebuild(t *testing.T) {
	a, err := NewAnalyzer("") // без сохранения
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	// Пустой анализатор — без смещения и без «чистой» оценки сетапа сетью.
	if b := a.Bias(Features{Ticker: "SBER", Regime: "тренд", Weekday: time.Thursday, Ind: indVector(0.5)}); b != 0 {
		t.Fatalf("без сделок смещение 0, got %.3f", b)
	}
	if e := a.NetEdge(Features{Ticker: "SBER", Regime: "тренд", Weekday: time.Thursday, Ind: indVector(0.5)}); e != 0 {
		t.Fatalf("без сделок NetEdge 0, got %.3f", e)
	}
	// Только прибыльные сделки → положительное смещение. Сеть подключаем только
	// после минимальной выборки: иначе ее выход на 1–2 сделках был бы шумом.
	wins := make([]trades.Trade, 0, minNetTrades)
	for i := 0; i < minNetTrades; i++ {
		tr := mkWin("SBER")
		tr.ID = fmt.Sprintf("win-%d", i)
		tr = syntheticOutcomeCash(tr)
		wins = append(wins, tr)
	}
	a.Rebuild(wins)
	feat := Features{Ticker: "SBER", Regime: "тренд", Weekday: time.Thursday, Ind: indVector(0.5), Strats: stratVector(0.5)}
	if b := a.Bias(feat); b <= 0 {
		t.Fatalf("прибыльный опыт даёт положительное смещение, got %.3f", b)
	}
	if e := a.NetEdge(feat); e <= 0 {
		t.Fatalf("прибыльный опыт даёт положительный NetEdge, got %.3f", e)
	}
	// Убыточные — отрицательное.
	a2, _ := NewAnalyzer("")
	losses := make([]trades.Trade, 0, minNetTrades)
	for i := 0; i < minNetTrades; i++ {
		tr := mkLoss("GAZP")
		tr.ID = fmt.Sprintf("loss-%d", i)
		tr = syntheticOutcomeCash(tr)
		losses = append(losses, tr)
	}
	a2.Rebuild(losses)
	feat2 := Features{Ticker: "GAZP", Regime: "боковик", Weekday: time.Friday, Ind: indVector(0.5), Strats: stratVector(0.5)}
	if b := a2.Bias(feat2); b >= 0 {
		t.Fatalf("убыточный опыт даёт отрицательное смещение, got %.3f", b)
	}
	if e := a2.NetEdge(feat2); e >= 0 {
		t.Fatalf("убыточный опыт даёт отрицательный NetEdge, got %.3f", e)
	}
}

// indVector возвращает вектор значений индикаторов (14 компонентов) со значением v.
func indVector(v float64) []float64 {
	out := make([]float64, nInd)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestDisabledAnalyzer(t *testing.T) {
	a, _ := NewAnalyzer("")
	a.on = false
	if a.Enabled() {
		t.Fatal("выключенный анализатор не должен быть enabled")
	}
	if b := a.Bias(Features{Ticker: "SBER"}); b != 0 {
		t.Fatalf("выключенный анализатор даёт 0, got %.3f", b)
	}
}

// TestInfoAndAccuracy — панель самоанализа: счётик сделок, глобальная статистика,
// per-тикер строки и «правильность» рекомендаций (доля совпадений с фактом).
func TestInfoAndAccuracy(t *testing.T) {
	a, _ := NewAnalyzer("")
	// 3 прибыльных + 1 убыточная по SBER (EV>0), 1 убыточная по пустой статистике без EV.
	trades := []trades.Trade{
		mkWin("SBER"), mkWin("SBER"), mkWin("SBER"),
		mkLoss("GAZP"), // по нему нет данных → EV=0, в accuracy не учитывается
	}
	for i := range trades {
		trades[i].ID = fmt.Sprintf("trade-%d", i)
		trades[i] = syntheticOutcomeCash(trades[i])
	}
	// Обучаем: правильный знак → SBER прибыльные, GAZP убыточная.
	a.Rebuild(trades)

	info := a.Info(trades)
	if !info.Enabled || info.Trades != len(trades) {
		t.Fatalf("Info: enabled=%v trades=%d, ожидали enabled и %d", info.Enabled, info.Trades, len(trades))
	}
	if info.Global.Count != len(trades) || info.Global.Wins != 3 {
		t.Fatalf("глобальная статистика неверна: %+v", info.Global)
	}
	// accuracy: только сделки с ненулевым EV тикера (SBER) учитываются, и все 3 совпали.
	acc := a.Accuracy(trades)
	if acc != 1.0 {
		t.Fatalf("accuracy должна быть 1.0 (3/3 по SBER), got %.2f", acc)
	}
	// По тикерам есть SBER (3 сделки) — с ненулевым положительным смещением.
	var sber *StatLine
	for i := range info.ByTicker {
		if info.ByTicker[i].Ticker == "SBER" {
			sber = &info.ByTicker[i]
		}
	}
	if sber == nil || sber.Bias <= 0 {
		t.Fatalf("SBER должен быть в byTicker с положительным смещением: %+v", info.ByTicker)
	}
}

// TestInfoDisabled — выключенный/пустой анализатор отдаёт корректный снимок.
func TestInfoDisabled(t *testing.T) {
	var a *Analyzer // nil
	info := a.Info(nil)
	if info.Enabled || info.Trades != 0 {
		t.Fatalf("nil-анализатор: %+v", info)
	}
}

// TestOutcomeLabel — метка-величина: 0 → 0.5, прибыль > 0.5, убыток < 0.5, и чем
// больше прибыль (убыток), тем ближе метка к 1 (0). Это «величина», а не только знак.
func TestOutcomeLabel(t *testing.T) {
	if v := outcomeLabel(0); v != 0.5 {
		t.Fatalf("нулевая доходность должна давать 0.5, got %.3f", v)
	}
	if lp, lm := outcomeLabel(5), outcomeLabel(-5); !(lp > 0.5 && lm < 0.5) {
		t.Fatalf("прибыль → >0.5, убыток → <0.5: +5=%.3f -5=%.3f", lp, lm)
	}
	if v := outcomeLabel(12); v <= outcomeLabel(5) {
		t.Fatalf("большая прибыль должна приближать метку к 1: 5→%.3f, 12→%.3f", outcomeLabel(5), v)
	}
	if v := outcomeLabel(-12); v >= outcomeLabel(-5) {
		t.Fatalf("больший убыток должен приближать метку к 0")
	}
}

// TestTrainOnMagnitude — сеть может обучиться на метке-величине (не только на знаке):
// после многократного обучения выход приближается к outcomeLabel.
func TestTrainOnMagnitude(t *testing.T) {
	net := newMLP()
	var x [NIn]float64
	x[0] = 0.8 // сильный положительный признак
	lbl := outcomeLabel(6)
	for i := 0; i < 2500; i++ {
		net.trainOne(x, lbl, 0.4)
	}
	if p := net.predict(x); p < lbl-0.08 {
		t.Fatalf("сеть не выучила величину исхода: out=%.3f label=%.3f", p, lbl)
	}
}

// TestVecFilterFeatures — показатели-фильтры входа раскладываются по правильным индексам
// входного вектора с корректным масштабированием (RVOL/нож в диапазон, булевы → 0/1).
func TestVecFilterFeatures(t *testing.T) {
	if NIn != 31+nStrats+3 { // +3 — контекст защитных отклонений (пик/нож/прочие)
		t.Fatalf("после добавления стратегий ожидали NIn=%d, got %d", 34+nStrats, NIn)
	}
	if idxHTFDown != nInd+16 {
		t.Fatalf("неверная раскладка индексов: nInd=%d idxHTFDown=%d (ожидали %d)", nInd, idxHTFDown, nInd+16)
	}
	if idxGatePeak != idxHTFDown+1 || idxGateWall != idxHTFDown+3 || idxStrats != idxGateWall+1 {
		t.Fatalf("блок контекста должен стоять между фильтрами и стратегиями: idxGatePeak=%d idxGateWall=%d idxStrats=%d", idxGatePeak, idxGateWall, idxStrats)
	}
	a, _ := NewAnalyzer("")
	x := a.vec(Features{
		Ind: indVector(0), Rvol: 3, DropPct: -20,
		TrendOK: true, HTFOK: true, HTFDown: false,
		GatePeak: 3, GateKnife: 1, GateWall: 5,
	})
	if x[idxRvol] < 0.99 || x[idxRvol] > 1.01 {
		t.Fatalf("Rvol=3 должен масштабироваться к ~1, got %.3f", x[idxRvol])
	}
	if x[idxDrop] < -1.01 || x[idxDrop] > -0.99 {
		t.Fatalf("DropPct=-20 должен масштабироваться к ~-1, got %.3f", x[idxDrop])
	}
	if x[idxTrendOK] != 1 || x[idxHTFOK] != 1 || x[idxHTFDown] != 0 {
		t.Fatalf("булевы признаки должны давать 0/1: %v %v %v", x[idxTrendOK], x[idxHTFOK], x[idxHTFDown])
	}
	// Контекст отклонений: 3/5 → 0.6, 1/5 → 0.2, 5/5 → 1 (насыщение на 5).
	if x[idxGatePeak] < 0.59 || x[idxGatePeak] > 0.61 || x[idxGateKnife] < 0.19 || x[idxGateKnife] > 0.21 || x[idxGateWall] < 0.99 {
		t.Fatalf("контекст гейтов должен масштабироваться /5: %v %v %v", x[idxGatePeak], x[idxGateKnife], x[idxGateWall])
	}
}

// TestTrainOnFilterFeature — сеть способна самообучаться по новому признаку-фильтру
// (idxTrendOK): прибыль коррелирует с включённым трендовым фильтром → сеть это выучивает.
func TestTrainOnFilterFeature(t *testing.T) {
	net := newMLP()
	for epoch := 0; epoch < 600; epoch++ {
		for _, on := range []float64{1, 1, 1, 0, 0, 0} {
			var v [NIn]float64
			v[idxTrendOK] = on
			net.trainOne(v, on, 0.3)
		}
	}
	var vOn, vOff [NIn]float64
	vOn[idxTrendOK] = 1
	vOff[idxTrendOK] = 0
	if p := net.predict(vOn); p < 0.75 {
		t.Fatalf("включённый фильтр-признак должен давать высокую вероятность, got %.3f", p)
	}
	if p := net.predict(vOff); p > 0.25 {
		t.Fatalf("выключенный фильтр-признак должен давать низкую вероятность, got %.3f", p)
	}
}

func stratVector(v float64) []float64 {
	out := make([]float64, nStrats)
	for i := range out {
		out[i] = v
	}
	return out
}
