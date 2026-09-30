package strategy

// revboost_test.go — тесты усиления отскоковых стратегий при «резком падении»:
// «отскок-уровень» и «ложный-пробой» теперь срабатывают/усиливаются при объёмном
// подтверждении отскока (RVOL ≥ 1.2) и перепроданности RSI(2) (дно паники).
// Без усиления: тот же сценарий с плоским объёмом не даёт сигнал (или слабее).

import "testing"

// плоское плато вокруг 100 с поддержкой 99.5 (ATR≈1), затем отскоковая свеча,
// коснувшаяся зоны поддержки и закрывшаяся выше. С объёмным подтверждением
// отскока стратегия «отскок-уровень» срабатывает; с плоским объёмом — Hold.
func TestBounceFiresOnVolumeConfirmedRecovery(t *testing.T) {
	mk := func(vol1000, volBoost bool) []Candle {
		cs := make([]Candle, 0, 26)
		lo, hi, cl := 1000.0, 1000.0, 1000.0
		if volBoost {
			hi, cl = 2600.0, 2600.0
		}
		_ = vol1000
		for i := 0; i < 20; i++ { // плато: High 100.5, Low 99.5, Close 100 (бары 0..19)
			cs = append(cs, Candle{High: 100.5, Low: 99.5, Close: 100, Volume: lo})
		}
		for i := 0; i < 4; i++ { // бары 20..23 — уже recent для rvolLast (высокий объём)
			cs = append(cs, Candle{High: 100.5, Low: 99.5, Close: 100, Volume: hi})
		}
		// бар 24 — всплеск вниз, бар 25 — отскок выше поддержки.
		cs = append(cs, Candle{High: 100.2, Low: 99.6, Close: 99.7, Volume: hi})
		cs = append(cs, Candle{High: 100.6, Low: 99.6, Close: 100.3, Volume: cl}) // последний — отскок
		return cs
	}

	s := bounce{Period: 20, ATRMult: 1.5}

	// С объёмным подтверждением (RVOL ≈ 2.6 из баров 21..25 к 16..20) — сигнал Buy.
	withVol := mk(true, true)
	r := s.Evaluate(withVol)
	if r.Signal != Buy || !r.Fired {
		t.Fatalf("объёмный отскок от поддержки должен дать Buy, got %s (%s)", r.Signal, r.Detail)
	}
	if r.Score < 0.3 || r.Score > 1 {
		t.Fatalf("score объёмного отскока вне разумного диапазона, got %.3f", r.Score)
	}

	// Плоский объём — без разворотной свечи и без RSI-перепрода = Hold (как раньше).
	flat := mk(true, false)
	r2 := s.Evaluate(flat)
	if r2.Fired {
		t.Fatalf("плоский отскок без подтверждения не должен срабатывать, got %s (%s)", r2.Signal, r2.Detail)
	}
}

// «Ложный пробой» вниз: прокол поддержки и закрытие обратно выше — покупка после
// резкого падения. Объёмный возврат усиливает score (буст +0.12) относительно
// базового прохода без объёма.
func TestFalseBreakRecoveryVolumeBoost(t *testing.T) {
	mk := func(volBoost bool) []Candle {
		cs := make([]Candle, 0, 26)
		v := 1000.0
		for i := 0; i < 20; i++ { // плато: High 100.5, Low 99.5, Close 100 (бары 0..19)
			cs = append(cs, Candle{High: 100.5, Low: 99.5, Close: 100, Volume: v})
		}
		if volBoost {
			v = 2600.0 // recent (бары 21..25) — высокий объём
		}
		for i := 0; i < 5; i++ { // бары 20..24
			cs = append(cs, Candle{High: 100.5, Low: 99.5, Close: 100, Volume: v})
		}
		// Бар 25 — «хвостовая» свеча-ложный пробой: пробивает поддержку вниз (Low 99.2)
		// и закрывается обратно ВЫШЕ (Close 100.1). Один бар: прокол + ложный возврат.
		cs = append(cs, Candle{High: 100.4, Low: 99.2, Close: 100.1, Volume: v})
		return cs
	}

	s := falseBreak{Period: 20, ATRMult: 0.75}

	r := s.Evaluate(mk(true))
	if r.Signal != Buy || !r.Fired {
		t.Fatalf("ложный пробой вниз с возвратом должен дать Buy, got %s (%s)", r.Signal, r.Detail)
	}

	rFlat := s.Evaluate(mk(false))
	if rFlat.Signal != Buy || !rFlat.Fired {
		t.Fatalf("ложный пробой без объёма должен срабатывать (базовая логика), got %s", rFlat.Signal)
	}
	// Объёмный возврат усиливает силу сигнала относительно базового прохода.
	if r.Score <= rFlat.Score {
		t.Fatalf("объёмный возврат должен усиливать score (got %.3f <= %.3f)", r.Score, rFlat.Score)
	}
}
