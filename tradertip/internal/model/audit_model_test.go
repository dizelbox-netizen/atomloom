package model

// Файл audit_model_test.go — Фаза 4 аудита: НЕЙРОСЕТЕВАЯ МОДЕЛЬ СДЕЛОК
// (internal/model) против независимой ре-деривации. Сверяются:
//   - консистентность размерности NIn = 34 + nStrats = 34 + strategy.NStrategies (49);
//   - vec()/vecUnlocked() — покомпонентная раскладка признаков (one-hot, масштабы,
//     клампы) против эталона на решётке значений;
//   - mlp.forward / mlp.trainOne — против ручного backprop (BCE + tanh + L2);
//   - outcomeLabel — против сигмоиды (0→0.5, ±большое → 0.02/0.98);
//   - сборка Bias = 0.7·statBias + 0.3·netBias и NetEdge = (out−0.5)·2;
//   - детерминизм Rebuild (два прогона на одних сделках — одинаковые веса);
//   - round-trip сохранения модели (save/load → побитово те же веса).
//
// Тесты не ходят в сеть — чистая арифметика над фиксированными данными.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// ------------------------------ размерность ------------------------------

// TestAuditModelDimensionConsistency — NIn следует из набора стратегий: ни один из
// трёх источников (константа в mlp.go, nStrats в analyzer.go, strategy.NStrategies)
// не должен разъехаться — иначе признаки модели молча рисуют нули на чужом месте.
func TestAuditModelDimensionConsistency(t *testing.T) {
	if got := 34 + nStrats; got != NIn {
		t.Fatalf("NIn=%d, ожидали 34+nStrats=%d", NIn, got)
	}
	if nStrats != strategy.NStrategies {
		t.Fatalf("nStrats=%d, strategy.NStrategies=%d — разночтение", nStrats, strategy.NStrategies)
	}
	if want := len(strategy.NameSet()); want != strategy.NStrategies {
		t.Fatalf("len(NameSet())=%d != NStrategies=%d", want, strategy.NStrategies)
	}
	// Фиксированная сумма признакового блока: 14 инд + vol + 3 реж + 5 дн + EV +
	// winrate + short + rvol + drop + trend + htfOK + htfDown + peak + knife + wall.
	if idxStrats != 34 {
		t.Fatalf("idxStrats=%d, ожидали 34 (начало блока стратегий)", idxStrats)
	}
	if idxStrats+nStrats != NIn {
		t.Fatalf("idxStrats+nStrats=%d != NIn=%d", idxStrats+nStrats, NIn)
	}
}

// --------------------------- reference: вектор ---------------------------

// refVec — независимое построение признакового вектора по документации полей
// Features (масштабы и клампы из комментариев в analyzer.go), без переиспользования
// реализаций-проверяемых. В schema 2 бывшие входы EV/WR зарезервированы и равны 0.
func refVec(f Features) [NIn]float64 {
	var x [NIn]float64
	for i := 0; i < nInd && i < len(f.Ind); i++ {
		x[idxInd+i] = refClamp(f.Ind[i], -1, 1)
	}
	x[idxVol] = refClamp(f.Vol/10, 0, 3)
	switch f.Regime {
	case "тренд":
		x[idxRegime] = 1
	case "боковик":
		x[idxRegime+1] = 1
	case "волатильность":
		x[idxRegime+2] = 1
	}
	if wd := int(f.Weekday); wd >= 1 && wd <= 5 {
		x[idxWeekday+wd-1] = 1
	}
	x[idxGlobalEV] = 0
	x[idxWinRate] = 0
	if f.IsShort {
		x[idxIsShort] = 1
	}
	x[idxRvol] = refClamp(f.Rvol/3, 0, 1)
	x[idxDrop] = refClamp(f.DropPct/20, -1, 1)
	x[idxTrendOK] = refB(f.TrendOK)
	x[idxHTFOK] = refB(f.HTFOK)
	x[idxHTFDown] = refB(f.HTFDown)
	x[idxGatePeak] = refClamp(f.GatePeak/5, 0, 1)
	x[idxGateKnife] = refClamp(f.GateKnife/5, 0, 1)
	x[idxGateWall] = refClamp(f.GateWall/5, 0, 1)
	for i := 0; i < nStrats && i < len(f.Strats); i++ {
		x[idxStrats+i] = refClamp(f.Strats[i], -1, 1)
	}
	return x
}

func refClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func refB(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// TestAuditVecReference — vec() против эталона на плотной решётке значений признаков
// (все ветки: режимы, дни недели, клампы, насыщение /5 контекста, обрезка Strats).
func TestAuditVecReference(t *testing.T) {
	a, err := NewAnalyzer("")
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	// Фиксируем прошлый опыт: по "REF" — 2 победы и 1 поражение, по "OTHER" — 1 победа.
	// Тогда тикерный EV("REF") = (5+4−2)/3 = 7/3, а ГЛОБАЛЬНЫЙ EV = (5+4+3−2)/4 = 2.5 —
	// они различаются, и референс зафиксирует, КАКУЮ именно статистику берёт vec().
	a.stats.Learn(trades.Trade{Ticker: "REF", Win: true, PnL: 1000, PnLPct: 5})
	a.stats.Learn(trades.Trade{Ticker: "REF", Win: true, PnL: 800, PnLPct: 4})
	a.stats.Learn(trades.Trade{Ticker: "REF", Win: false, PnL: -400, PnLPct: -2})
	a.stats.Learn(trades.Trade{Ticker: "OTHER", Win: true, PnL: 600, PnLPct: 3})

	tickEV, globalEV := a.stats.EV("REF")
	if math.Abs(tickEV-7.0/3) > 1e-9 {
		t.Fatalf("опорный тикерный EV=%.6f, ожидали 7/3", tickEV)
	}
	if math.Abs(globalEV-2.5) > 1e-9 {
		t.Fatalf("опорный глобальный EV=%.6f, ожидали 2.5 (различие тикер/глобал должно быть)", globalEV)
	}

	weeks := []time.Weekday{time.Sunday, time.Monday, time.Wednesday, time.Saturday}
	regimes := []string{"", "тренд", "боковик", "волатильность", "флэт"}
	for _, wd := range weeks {
		for _, reg := range regimes {
			f := Features{
				Ind: []float64{1.5, -2, 0.7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
				Vol: 40.0, Regime: reg, Weekday: wd, Ticker: "REF",
				Rvol: 9, DropPct: -50, TrendOK: true, HTFOK: false, HTFDown: true,
				GatePeak: 12, GateKnife: 5, GateWall: 1,
				Strats: []float64{2, -0.3, 0.9, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1},
			}
			got := a.vec(f)
			// Агрегаты поздних исходов не меняют вектор сохранённого входа.
			want := refVec(f)
			for i := 0; i < NIn; i++ {
				if math.Abs(got[i]-want[i]) > 1e-12 {
					t.Fatalf("vec[%d] = %.6f, эталон %.6f (wd=%v reg=%q)", i, got[i], want[i], wd, reg)
				}
			}
			// Ожидаемые «маркерные» позиции для этого теста.
			if got[idxVol] != 3 || got[idxRvol] != 1 || got[idxDrop] != -1 || got[idxGatePeak] != 1 {
				t.Fatalf("насыщение не по эталону: vol=%v rvol=%v drop=%v peak=%v",
					got[idxVol], got[idxRvol], got[idxDrop], got[idxGatePeak])
			}
		}
	}
}

// TestAuditVecUnlockedEqualsVec — две копии построения вектора (vec vs vecUnlocked)
// не должны разойтись: при равной статистике параллель прямого пути = путь reaдывания.
func TestAuditVecUnlockedEqualsVec(t *testing.T) {
	a, _ := NewAnalyzer("")
	a.stats.Learn(trades.Trade{Ticker: "REF", Win: true, PnL: 1000, PnLPct: 5})
	f := Features{
		Ind: []float64{0.2, -0.3, 0.4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		Vol: 12, Regime: "волатильность", Weekday: time.Friday, Ticker: "REF",
		IsShort: true, Rvol: 2.4, DropPct: -6, TrendOK: false, HTFOK: true, HTFDown: false,
		GatePeak: 2, GateKnife: 0, GateWall: 4, Strats: []float64{0.5},
	}
	withLock := a.vec(f)
	// vecUnlocked полагается на a.stats уже без внутренней блокировки; вызываем
	// напрямую в тесте (аналогично внутренним путям Learn/Rebuild).
	unlocked := a.vecUnlocked(f)
	for i := 0; i < NIn; i++ {
		if withLock[i] != unlocked[i] {
			t.Fatalf("vec и vecUnlocked разошлись на x[%d]: %f vs %f", i, withLock[i], unlocked[i])
		}
	}
}

// ----------------------- reference: MLP (forward) -----------------------

// refForward — прямой проход сети по ручным формулам: скрытый = tanh(W1·x+B1),
// выход = sigmoid(W2·h+B2).
func refForward(m *mlp, x [NIn]float64) (h [nHidden]float64, out float64) {
	for i := 0; i < nHidden; i++ {
		z := m.B1[i]
		for j := 0; j < NIn; j++ {
			z += m.W1[i][j] * x[j]
		}
		h[i] = math.Tanh(z)
	}
	z := m.B2
	for i := 0; i < nHidden; i++ {
		z += m.W2[i] * h[i]
	}
	out = 1 / (1 + math.Exp(-z))
	return h, out
}

// refTrainOne — один SGD-шаг с L2-затуханием по формулам обучения BCE+tanh:
// dL/dz_out = out−label; dH = W2·(out−label)·(1−h²); W2 ← W2·(1−lr·wd) − lr·(out−label)·h;
// B2 ← B2 − lr·(out−label); W1 ← W1·(1−lr·wd) − lr·dH·x; B1 ← B1 − lr·dH.
func refTrainOne(m *mlp, x [NIn]float64, label, lr float64) {
	h, out := refForward(m, x)
	deltaOut := out - label
	// сохраняем исходные выходные веса для dH (обновление W2 не должно влиять на dH).
	W2 := m.W2
	var dH [nHidden]float64
	for i := 0; i < nHidden; i++ {
		dH[i] = W2[i] * deltaOut * (1 - h[i]*h[i])
	}
	for i := 0; i < nHidden; i++ {
		m.W2[i] = m.W2[i]*(1-lr*wd) - lr*deltaOut*h[i]
	}
	m.B2 -= lr * deltaOut
	for i := 0; i < nHidden; i++ {
		for j := 0; j < NIn; j++ {
			m.W1[i][j] = m.W1[i][j]*(1-lr*wd) - lr*dH[i]*x[j]
		}
		m.B1[i] -= lr * dH[i]
	}
}

// TestAuditMLPForwardReference — forward сети против ручного прохода (реализация
// дублирует математику, но не алгоритм: поэлементная сверка на детерминированных весах).
func TestAuditMLPForwardReference(t *testing.T) {
	m1 := newMLP()
	m2 := *m1 // копия значений — те же детерминированные веса (seed фиксирован)
	xs := [][]float64{
		{0.1, -0.2, 0.3, 0.05, -0.11},
		{1, 0, 0, 0, 0},
		{-0.9, 0.8, -0.7, 0.6, 0},
	}
	for _, base := range xs {
		var x [NIn]float64
		for i, v := range base {
			x[i] = v
		}
		h1, o1 := m1.forward(x)
		h2, o2 := refForward(&m2, x)
		if math.Abs(o1-o2) > 1e-12 {
			t.Fatalf("forward выход: %v vs %v", o1, o2)
		}
		for i := 0; i < nHidden; i++ {
			if math.Abs(h1[i]-h2[i]) > 1e-12 {
				t.Fatalf("forward скрытый нейрон %d: %v vs %v", i, h1[i], h2[i])
			}
		}
	}
}

// TestAuditMLPBackpropReference — trainOne против ручного backprop: после обучения
// на пучке образцов параметры позлементно совпадают с эталоном (ULP-допуск на порядок
// операций суммирования не нужен — порядок тот же, берём малый запас).
func TestAuditMLPBackpropReference(t *testing.T) {
	samples := []struct {
		idx      int
		v, label float64
	}{
		{0, 0.9, 1}, {0, -0.9, 0}, {1, 0.6, 1}, {1, -0.6, 0},
		{idxRvol, 0.8, 1}, {idxHTFOK, 0.7, 1}, {idxIsShort, 0.9, 0},
	}
	mSUT := newMLP() // system under test
	mRef := newMLP() // эталон
	mSUT2 := *mSUT
	mRef2 := *mRef
	for epoch := 0; epoch < 5; epoch++ {
		for _, sample := range samples {
			var x [NIn]float64
			x[sample.idx] = sample.v
			// Несколько разных шагов обучения (разные lr) на одном образце.
			for k := 0; k < 3; k++ {
				mSUT2.trainOne(x, sample.label, 0.05+float64(k)*0.005)
				refTrainOne(&mRef2, x, sample.label, 0.05+float64(k)*0.005)
			}
		}
	}
	const tol = 1e-9
	for i := 0; i < nHidden; i++ {
		if math.Abs(mSUT2.W2[i]-mRef2.W2[i]) > tol {
			t.Fatalf("W2[%d] разошёлся: %#.12g vs %#.12g", i, mSUT2.W2[i], mRef2.W2[i])
		}
		if math.Abs(mSUT2.B1[i]-mRef2.B1[i]) > tol {
			t.Fatalf("B1[%d] разошёлся: %#.12g vs %#.12g", i, mSUT2.B1[i], mRef2.B1[i])
		}
		for j := 0; j < NIn; j++ {
			if math.Abs(mSUT2.W1[i][j]-mRef2.W1[i][j]) > tol {
				t.Fatalf("W1[%d][%d] разошёлся: %#.12g vs %#.12g", i, j, mSUT2.W1[i][j], mRef2.W1[i][j])
			}
		}
	}
	if math.Abs(mSUT2.B2-mRef2.B2) > tol {
		t.Fatalf("B2 разошёлся: %#.12g vs %#.12g", mSUT2.B2, mRef2.B2)
	}
}

// ----------------------- reference: outcomeLabel -----------------------

func refOutcomeLabel(pnlPct float64) float64 {
	v := 0.5 + 0.5*math.Tanh(pnlPct/outcomeTau)
	if v < 0.02 {
		return 0.02
	}
	if v > 0.98 {
		return 0.98
	}
	return v
}

// TestAuditOutcomeLabelReference — сигмоида величины исхода: 0→0.5, ±4.5→±Tanh(1),
// насыщение на ±больших.
func TestAuditOutcomeLabelReference(t *testing.T) {
	for _, p := range []float64{-50, -20, -9, -4.5, -1, 0, 1, 4.5, 9, 20, 50} {
		if got, want := outcomeLabel(p), refOutcomeLabel(p); got != want {
			t.Fatalf("outcomeLabel(%v)=%v, эталон %v", p, got, want)
		}
	}
}

// --------------------- интеграция Bias / NetEdge ---------------------

// TestAuditBiasComposite — Bias() собирается как 0.7·статистика + 0.3·сеть, где сеть
// входит только после minNetTrades, а NetEdge — «чистая» ветка (out−0.5)·2.
// Статистическая ветка — RegimeBias (24.10.2026): затухающий по времени опыт с
// раздельным учётом по режиму рынка; сделкам ставим свежие даты (age ≈ 0), чтобы
// затухание не меняло вес (проверка сборки, не полураспада — он в TestRegimeBiasDecay).
func TestAuditBiasComposite(t *testing.T) {
	a, _ := NewAnalyzer("")
	n := minNetTrades
	fresh := time.Now().UTC().Format(time.RFC3339)
	tradesList := make([]trades.Trade, 0, n)
	for i := 0; i < n; i++ {
		tradesList = append(tradesList, syntheticModelDecision(trades.Trade{ID: fmt.Sprintf("fresh-%d", i), Ticker: "REF", ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 105, Ind: indVector(0.4), EntryStrats: stratVector(0.4), Win: true, PnL: 1000, PnLPct: 5,
			EntryTime: fresh, ExitTime: fresh, Regime: "тренд"}))
	}
	a.Rebuild(tradesList)
	f := Features{Ticker: "REF", Regime: "тренд", Weekday: time.Wednesday,
		Ind: indVector(0.4), Strats: stratVector(0.4)}
	net, stat := a.net, a.stats
	out := net.predict(a.vec(f))
	wantNet := (out - 0.5) * 2
	if got := a.NetEdge(f); math.Abs(got-wantNet) > 1e-12 {
		t.Fatalf("NetEdge=%v, ожидали (out−0.5)·2=%v", got, wantNet)
	}
	wantStat := 0.7*stat.RegimeBias("REF", "тренд", time.Now()) + 0.3*wantNet
	// Допуск 1e-9: RegimeBias внутри Bias берёт своё time.Now() — микросекундный
	// сдвиг возраста слегка меняет вес затухания (полураспад 6 дней ≈ 2e-9/с).
	if got := a.Bias(f); math.Abs(got-wantStat) > 1e-9 {
		t.Fatalf("Bias=%v, ожидали 0.7·stat+0.3·net=%v", got, wantStat)
	}
}

// TestAuditRebuildDeterministic — два переобучения на одном списке сделок дают
// идентичную модель (источник случайности локален и посеян). Ловит зависимость от
// глобального rand и скрытую мутацию входного списка.
func TestAuditRebuildDeterministic(t *testing.T) {
	build := func() []trades.Trade {
		out := make([]trades.Trade, 0, 24)
		day := 1
		for i := 0; i < 24; i++ {
			w := i%3 != 0
			pct := 4.0
			if !w {
				pct = -2.5
			}
			out = append(out, syntheticModelDecision(trades.Trade{
				ID: "id-" + string(rune('A'+i)), Ticker: "REF", ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 100 + pct,
				ExitTime: time.Date(2026, 9, day, 12, i%50, 0, 0, time.UTC).Format(time.RFC3339),
				Win:      w, PnL: pct * 200, PnLPct: pct, Regime: "боковик",
				EntryTime: time.Date(2026, 9, day, 10, i%50, 0, 0, time.UTC).Format(time.RFC3339),
				Ind:       indVector(0.1 * float64(i%7)),
				EntryRvol: 0.5 + 0.1*float64(i%6), EntryStrats: stratVector(0.2 * float64(i%4)),
			}))
			day = day + 1 + i%2
		}
		return out
	}
	tl := build()
	a1, _ := NewAnalyzer("")
	a2, _ := NewAnalyzer("")
	a1.Rebuild(tl)
	a2.Rebuild(build()) // ещё раз из тех же данных (отдельные объекты)
	d1, _ := a1.net.marshal()
	d2, _ := a2.net.marshal()
	if string(d1) != string(d2) {
		t.Fatalf("модель после Rebuild недетерминирована:\n%s\n%s", d1, d2)
	}
	if a1.nTr != len(tl) {
		t.Fatalf("nTr=%d, ожидали len(tradesList)=%d (счётчик не накапливается)", a1.nTr, len(tl))
	}
	if g, _ := a1.stats.snapshot(); g.N != len(tl) {
		t.Fatalf("глобальная N=%d после Rebuild, ожидали %d", g.N, len(tl))
	}
}

// TestAuditPersistRoundtrip — сохранение/загрузка модели: веса и статистика до
// и после совпадают побитово (JSON-float64 туда-обратно без потерь не гарантирован —
// сверяем с малым допуском).
func TestAuditPersistRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "model.json")
	a1, err := NewAnalyzer(path)
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	tl := []trades.Trade{
		{ID: "roundtrip-1", Ticker: "REF", ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 105, Win: true, PnL: 1000, PnLPct: 5, EntryTime: "2026-09-01T10:00:00+03:00", ExitTime: "2026-09-01T12:00:00+03:00",
			Regime: "тренд", Ind: indVector(0.3), EntryRvol: 1.2, EntryStrats: stratVector(0.1)},
		{ID: "roundtrip-2", Ticker: "REF", ContextSource: "snapshot", CommissionSource: "broker", Qty: 200, EntryPrice: 100, ExitPrice: 98, Win: false, PnL: -400, PnLPct: -2, EntryTime: "2026-09-02T10:00:00+03:00", ExitTime: "2026-09-02T12:00:00+03:00",
			Regime: "тренд", Ind: indVector(0.3), EntryRvol: 0.9, EntryStrats: stratVector(0.1)},
	}
	for i := range tl {
		tl[i] = syntheticModelDecision(tl[i])
	}
	a1.Rebuild(tl)

	b1, _ := a1.net.marshal()
	a1b, _ := a1.net.marshal()
	if string(b1) != string(a1b) {
		t.Fatal("baseline: marshal нестабилен")
	}

	// грузим из файла (другой объект анализатора).
	a2, err := NewAnalyzer(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if a2.nTr != len(tl) || a2.Info(nil).NeedsRebuild {
		t.Fatal("round-trip fixture did not train and restore its records")
	}
	b2, _ := a2.net.marshal()
	if string(b2) != string(b1) {
		t.Fatalf("модель после round-trip изменила веса:\n%s\n%s", b1, b2)
	}
	if a2.nTr != a1.nTr {
		t.Fatalf("nTr=%d после load, ожидали %d", a2.nTr, a1.nTr)
	}
	g1, _ := a1.stats.snapshot()
	g2, _ := a2.stats.snapshot()
	if g1.N != g2.N || g1.Wins != g2.Wins {
		t.Fatalf("статистика после round-trip: %+v vs %+v", g1, g2)
	}
}

// TestAuditResetOnIncompatibleModel — несовместимая размерность весов (старая сеть)
// сбрасывается к чистому состоянию при загрузке, а не молча дополняется нулями
// (unmarshal сам бы дописал недостающие веса нулями — сеть стала бы «0.5 на любом входе»).
func TestAuditResetOnIncompatibleModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "model.json")
	// Пишем файл с заведомо меньшей размерностью W1 (2 входа вместо NIn).
	bad := json.RawMessage(`{"w1": [[0.1,0.2],[0.3,0.4]], "b1": [0,0], "w2": [0,0], "b2": 0}`)
	p := persisted{FeatureSchemaVersion: featureSchemaVersion, TrainingPolicyVersion: trainingPolicyVersion, Net: bad, NTr: 0, History: []trades.Trade{}, Training: TrainingReport{DatasetSHA256: datasetDigest([]trades.Trade{})}}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	a, err := NewAnalyzer(path)
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	if a.nTr != 0 {
		t.Fatalf("несовместимая модель должна сбрасывать nTr к 0, got %d", a.nTr)
	}
	if a.stats.global.N != 0 {
		t.Fatalf("несовместимая модель должна сбрасывать статистику, got N=%d", a.stats.global.N)
	}
	// Свежая сеть — детерминированные веса от modelSeed, первый вес — не 0.1.
	w := a.net.W1[0][0]
	if w == 0.1 || w == 0 {
		t.Fatalf("веса не сброшены к новой инициализации (w1[0][0]=%v)", w)
	}
}
