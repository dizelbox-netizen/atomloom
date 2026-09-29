package strategy

import "testing"

// TestTurtleBreakoutSignal — «Черепаха»: сильный пробой закрытием 20-периодного
// максимума даёт Buy, такой же пробой минимума — Sell, внутри канала — Hold.
func TestTurtleBreakoutSignal(t *testing.T) {
	tur := NewTurtle()
	// Консолидация ~25 баров вокруг 100, затем скачок: закрытие за 20-барный High.
	up := candlesConsolidate(26, 100, 12)
	r := tur.Evaluate(up)
	if r.Signal != Buy || !r.Fired || r.Score <= 0 {
		t.Fatalf("черепаха на пробое верха: %+v (ожидали Buy)", r)
	}
	// Пробой низа: консолидация 300, затем резкое падение закрытием ниже 20-барного Low.
	down := candlesConsolidate(26, 300, -12)
	if rD := tur.Evaluate(down); rD.Signal != Sell || !rD.Fired || rD.Score >= 0 {
		t.Fatalf("черепаха на пробое низа: %+v (ожидали Sell)", rD)
	}
	// Плоский ряд — внутри канала, сигнала нет (прокол слабый).
	csF := candlesUp(25, 100, 0)
	if rF := tur.Evaluate(csF); rF.Signal != Hold || rF.Fired {
		t.Fatalf("черепаха во флэте: %+v (ожидали Hold)", rF)
	}
	// Мало данных — Hold.
	if r0 := tur.Evaluate(candlesUp(3, 100, 1)); r0.Signal != Hold {
		t.Fatalf("черепаха при малых данных: %+v (ожидали Hold)", r0)
	}
}

// TestDualMomentumSignal — «Двойной моментум»: устойчивый рост за окно И цена над
// SMA → Buy; падение под SMA → Sell; без данных/флэт — Hold.
func TestDualMomentumSignal(t *testing.T) {
	dm := NewDualMomentum()
	// 220 баров постоянного роста от 100 → далеко над SMA(200).
	up := candlesUp(220, 100, 5)
	r := dm.Evaluate(up)
	if r.Signal != Buy || !r.Fired || r.Score <= 0 {
		t.Fatalf("двойной-моментум в росте: %+v (ожидали Buy)", r)
	}
	// Постоянное падение от 400 → под SMA(200).
	down := candlesUp(220, 400, -5)
	if rD := dm.Evaluate(down); rD.Signal != Sell || !rD.Fired || rD.Score >= 0 {
		t.Fatalf("двойной-моментум в падении: %+v (ожидали Sell)", rD)
	}
	// Флэт — моментум ~0 ниже MinMomentum → Hold.
	flat := candlesUp(220, 100, 0)
	if rF := dm.Evaluate(flat); rF.Signal != Hold {
		t.Fatalf("двойной-моментум во флэте: %+v (ожидали Hold)", rF)
	}
	// Мало данных — Hold.
	if r0 := dm.Evaluate(candlesUp(5, 100, 1)); r0.Signal != Hold {
		t.Fatalf("двойной-моментум при малых данных: %+v (ожидали Hold)", r0)
	}
}

// TestConnorsRSIRobust — ConnorsRSI не паникует и ведёт себя безопасно на границах:
// недостаток данных → Hold, плоский ряд → Hold (нет тренда и перепроданности).
func TestConnorsRSIRobust(t *testing.T) {
	cr := NewConnorsRSI()
	if got := cr.(connorsRSI).Name(); got != "коннорс-rsi" {
		t.Fatalf("Name() = %q, ожидали «коннорс-rsi»", got)
	}
	// Мало данных → Hold.
	if r := cr.Evaluate(candlesUp(5, 100, 1)); r.Signal != Hold {
		t.Fatalf("connors-rsi при малых данных: %+v (ожидали Hold)", r)
	}
	// Длинный плоский ряд → нет сигнала (CRSI нейтрален).
	if r := cr.Evaluate(candlesUp(260, 100, 0)); r.Fired {
		t.Fatalf("connors-rsi во флэте не должен срабатывать: %+v", r)
	}
}

// candlesUp строит ряд свечей с постоянным приростом step (0 — флэт), начиная с base.
func candlesUp(n int, base, step float64) []Candle {
	out := make([]Candle, n)
	p := base
	for i := 0; i < n; i++ {
		out[i] = Candle{High: p + 2, Low: p - 2, Close: p, Volume: 1000}
		p += step
	}
	return out
}

// candlesConsolidate строит flat-ряд длиной n вокруг base (High=+2, Low=−2),
// затем добавляет ОДИН скачок на delta от base (закрытие выходит за канал).
func candlesConsolidate(n int, base, delta float64) []Candle {
	out := candlesUp(n, base, 0)
	final := base + delta
	out = append(out, Candle{High: final + 2, Low: final - 2, Close: final, Volume: 3000})
	return out
}
