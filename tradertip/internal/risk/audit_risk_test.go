package risk

// Файл audit_risk_test.go — Фаза 3 аудита: РИСК-БЛОК (internal/risk) против
// независимых эталонных реализаций на одних и тех же входах (допуск 1e-6).
// Подход: решётки входов (grid) по формулам задокументированной семантики,
// ре-деривированные отдельно от кода. MarketOpen — эксгауст по границам
// торговой сессии и дням недели. Update — дифференциальный прогон
// многосессионной последовательности против независимого автомата состояния.
//
// Тесты не ходят в сеть — чистая арифметика над конфигом.

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// refMarketOpen — независимая ре-деривация задокументированной семантики:
// пн–пт, 10:00–22:45 по МСК включительно (вечерняя сессия, границы включены).
func refMarketOpen(t time.Time) bool {
	m := t.In(MSK)
	wd := m.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	min := m.Hour()*60 + m.Minute()
	return min >= 10*60 && min <= 22*60+45
}

// refStops — ре-деривация: UseVolStop при vol>0 → 2×/3×, иначе фикс. %;
// стражи нулевых порогов.
func refStops(cfg Config, price, vol float64) (stop, take float64) {
	sp, tp := cfg.StopPct, cfg.TakePct
	if cfg.UseVolStop && vol > 0 {
		sp, tp = 2*vol, 3*vol
	}
	if sp <= 0 {
		sp = 0.05
	}
	if tp <= 0 {
		tp = 0.15
	}
	return price * (1 - sp), price * (1 + tp)
}

func refSharesRisk(price, stopDist, deposit, perTradeRisk float64) int {
	return int(deposit * perTradeRisk / (price * stopDist))
}

// refPositionSize — ре-деривация через ограничение min(risk, cap).
func refPositionSize(cfg Config, price, stopDist, free, deposit float64) (int, string) {
	if price <= 0 || free <= 0 || deposit <= 0 || stopDist <= 0 {
		return 0, ""
	}
	shares := refSharesRisk(price, stopDist, deposit, cfg.PerTradeRisk)
	if cfg.MaxPosShare > 0 {
		if capN := int(deposit * cfg.MaxPosShare / price); shares > capN {
			shares = capN
		}
	}
	if shares <= 0 {
		return 0, ""
	}
	return shares, ""
}

// refShortSize — ре-деривация: риск → плечо-маржа → диверсификация.
func refShortSize(cfg Config, price, stopDist, free, deposit float64) (int, string) {
	if price <= 0 || free <= 0 || deposit <= 0 || stopDist <= 0 {
		return 0, ""
	}
	lev := cfg.ShortLeverage
	if lev < 1 {
		lev = 1
	}
	shares := refSharesRisk(price, stopDist, deposit, cfg.PerTradeRisk)
	if levShares := int(free * lev / price); shares > levShares {
		shares = levShares
	}
	if cfg.MaxShortShare > 0 {
		if capN := int(deposit * cfg.MaxShortShare / price); shares > capN {
			shares = capN
		}
	}
	if shares <= 0 {
		return 0, ""
	}
	return shares, ""
}

// ---------- MarketOpen: эксгауст по границам ----------

func TestAuditMarketOpenGrid(t *testing.T) {
	// Четверг стартового дня тестового файла; пройдём всю неделю.
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, MSK) // вторник
	for d := 0; d < 7; d++ {
		day := start.AddDate(0, 0, d)
		for min := 0; min < 24*60; min += 5 {
			ts := day.Add(time.Duration(min) * time.Minute)
			want := refMarketOpen(ts)
			got := MarketOpen(ts)
			if got != want {
				t.Errorf("[%s %02d:%02d] got=%v want=%v",
					ts.Format("2006-01-02 Mon"), ts.Hour(), ts.Minute(), got, want)
			}
		}
	}
	// Точные границы включены/исключены.
	thu := time.Date(2026, 9, 3, 0, 0, 0, 0, MSK) // четверг
	cases := []struct {
		t          time.Time
		want       bool
		constraint string
	}{
		{thu.Add(9*time.Hour + 59*time.Minute), false, "09:59 — до открытия"},
		{thu.Add(10 * time.Hour), true, "10:00 — открытие включено"},
		{thu.Add(22*time.Hour + 44*time.Minute), true, "22:44 — до закрытия"},
		{thu.Add(22*time.Hour + 45*time.Minute), true, "22:45 — закрытие включено"},
		{thu.Add(22*time.Hour + 46*time.Minute), false, "22:46 — после закрытия"},
		{thu.Add(23 * time.Hour), false, "23:00 — ночь"},
	}
	for _, c := range cases {
		if got := MarketOpen(c.t); got != c.want {
			t.Errorf("граница %s: got=%v want=%v (%s)", c.t.Format("15:04"), got, c.want, c.constraint)
		}
	}
}

// ---------- PositionSize / ShortSize: решётки ----------

func TestAuditPositionSizeGrid(t *testing.T) {
	cfg := DefaultConfig()
	for _, ptr := range []float64{0.005, 0.01, 0.02} {
		for _, mps := range []float64{0.02, 0.05, 1.0} {
			cfg.PerTradeRisk, cfg.MaxPosShare = ptr, mps
			for _, price := range []float64{1, 57.5, 100, 3450.25} {
				for _, sd := range []float64{0.01, 0.05, 0.17} {
					for _, dep := range []float64{10_000, 1_000_000} {
						for _, free := range []float64{0, dep / 10, dep} {
							steps, _ := positionSize(cfg, price, sd, free, dep)
							want, _ := refPositionSize(cfg, price, sd, free, dep)
							if steps != want {
								t.Errorf("ptr=%.3g mps=%.3g price=%.3g sd=%.3g dep=%.0f free=%.0f: got=%d want=%d",
									ptr, mps, price, sd, dep, free, steps, want)
							}
						}
					}
				}
			}
		}
	}
}

func TestAuditShortSizeGrid(t *testing.T) {
	cfg := DefaultConfig()
	for _, ptr := range []float64{0.01, 0.03} {
		for _, lev := range []float64{0.5, 1, 1, 2, 3} {
			for _, mss := range []float64{0, 0.02, 0.05, 1.0} {
				cfg.PerTradeRisk, cfg.ShortLeverage, cfg.MaxShortShare = ptr, lev, mss
				for _, price := range []float64{1, 100, 2500} {
					for _, sd := range []float64{0.02, 0.1} {
						for _, dep := range []float64{5000, 500_000} {
							for _, free := range []float64{dep / 20, dep / 2, dep} {
								steps, _ := shortSize(cfg, price, sd, free, dep)
								want, _ := refShortSize(cfg, price, sd, free, dep)
								if steps != want {
									t.Errorf("ptr=%.3g lev=%.3g mss=%.3g price=%.3g sd=%.3g dep=%.0f free=%.0f: got=%d want=%d",
										ptr, lev, mss, price, sd, dep, free, steps, want)
								}
							}
						}
					}
				}
			}
		}
	}
}

// ---------- Stops: решётка ----------

func TestAuditStopsGrid(t *testing.T) {
	cfg := DefaultConfig()
	for _, useVol := range []bool{false, true, true, false} {
		for _, vol := range []float64{0, 0.005, 0.02, 0.08} {
			for _, sp := range []float64{0, 0.03, 0.05} {
				for _, tp := range []float64{0, 0.1, 0.15} {
					for _, price := range []float64{0.01, 1, 100, 5000} {
						cfg.UseVolStop, cfg.StopPct, cfg.TakePct = useVol, sp, tp
						stop, take := stops(cfg, price, vol)
						wantStop, wantTake := refStops(cfg, price, vol)
						if math.Abs(stop-wantStop) > 1e-6*math.Max(1, math.Abs(wantStop)) ||
							math.Abs(take-wantTake) > 1e-6*math.Max(1, math.Abs(wantTake)) {
							t.Errorf("vol-stops: useVol=%v vol=%.3g sp=%.3g tp=%.3g price=%.3g: got (%.4g,%.4g) want (%.4g,%.4g)",
								useVol, vol, sp, tp, price, stop, take, wantStop, wantTake)
						}
					}
				}
			}
		}
	}
}

// ---------- Update: дифференциальный автомат ----------

// refUpdate — независимая ре-деривация автомата состояния (документированная
// семантика): смена дня → сброс базы; капитал ≤ 0 → запретительный стоп;
// восстановление положительного капитала → новая база; DayPnL против DayStart;
// circuit breaker при просадке ≤ −MaxDailyLoss; самовосстановление Halted.
func refUpdate(st State, cfg Config, equity float64, now time.Time) State {
	day := now.In(MSK)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, MSK)
	if st.Day.IsZero() || !st.Day.Equal(dayStart) {
		st = State{Day: dayStart, DayStart: equity, OpenPositions: st.OpenPositions}
	}
	if equity <= 0 {
		st.Day = dayStart
		if st.DayStart > 0 {
			st.DayPnL = -1
		} else {
			st.DayStart = equity
			st.DayPnL = 0
		}
		st.Halted = true
		st.HaltReason = "капитал <= 0"
		return st
	}
	if st.DayStart <= 0 {
		st.DayStart = equity
		st.DayPnL = 0
		st.Halted = false
		st.HaltReason = ""
	}
	st.Day = dayStart
	st.DayPnL = (equity - st.DayStart) / st.DayStart
	if cfg.MaxDailyLoss > 0 && st.DayPnL <= -cfg.MaxDailyLoss {
		st.Halted = true
		st.HaltReason = fmt.Sprintf("дневной лимит просадки: %.2f%% (порог -%.0f%%)",
			st.DayPnL*100, cfg.MaxDailyLoss*100)
	} else if st.Halted {
		st.Halted = false
		st.HaltReason = ""
	}
	return st
}

func assertStateEq(t *testing.T, tag string, got, want State) {
	t.Helper()
	if !got.Day.Equal(want.Day) || !approx(got.DayStart, want.DayStart) ||
		!approx(got.DayPnL, want.DayPnL) || got.Halted != want.Halted ||
		got.OpenPositions != want.OpenPositions || got.HaltReason != want.HaltReason {
		t.Errorf("%s: got %+v want %+v", tag, got, want)
	}
}

func TestAuditUpdateDifferential(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxDailyLoss = 0.005 // узкий порог, чтобы прогонять и триггер, и восстановление
	e := New(cfg)

	// Последовательность: два дня с разными траекториями капитала.
	// Старт понедельник 2026-09-07.
	day1 := time.Date(2026, 9, 7, 0, 0, 0, 0, MSK)
	day2 := time.Date(2026, 9, 8, 0, 0, 0, 0, MSK)

	steps := []struct {
		tag    string
		equity float64
		now    time.Time
	}{
		{"д1 старт", 100_000, day1.Add(10*time.Hour + 5*time.Minute)},
		{"д1 серия", 99_600, day1.Add(10*time.Hour + 30*time.Minute)},
		{"д1 просадка -0.5%", 99_500, day1.Add(11 * time.Hour)},               // граница порога (99_500/100000-1 = -0.005)
		{"д1 глубже порога", 99_200, day1.Add(11*time.Hour + 30*time.Minute)}, // → триггер
		{"д1 гейт входов", 99_200, day1.Add(12 * time.Hour)},                  // halted остаётся
		{"д1 восстановление", 99_800, day1.Add(13 * time.Hour)},               // self-heal
		{"д1 робот снова упал", 99_300, day1.Add(14 * time.Hour)},             // опять триггер
		{"д2 новое утро", 99_500, day2.Add(10*time.Hour + 10*time.Minute)},    // сброс дня
		{"д2 рост", 100_500, day2.Add(12 * time.Hour)},
		{"д2 нулевой капитал", 0, day2.Add(13 * time.Hour)}, // запретительный стоп
		{"д2 восстановление после 0", 60_000, day2.Add(13*time.Hour + 5*time.Minute)},
		{"д2 подтверждение", 60_000, day2.Add(15 * time.Hour)},
	}

	// Несколько независ. движков на одинаковой трассе (SetState/мульти-день).
	want := State{}
	for _, s := range steps {
		st := e.Update(s.equity, s.now)
		want = refUpdate(want, cfg, s.equity, s.now)
		assertStateEq(t, s.tag, st, want)
	}

	// Отдельная трасса: SetState в середине дня сохраняет базу (рестарт).
	e2 := New(cfg)
	dayX := time.Date(2026, 9, 14, 0, 0, 0, 0, MSK) // понедельник
	e2.Update(100_000, dayX.Add(10*time.Hour))
	e2.Update(97_000, dayX.Add(11*time.Hour)) // −3%
	gotSt := e2.State()
	if !gotSt.Halted {
		t.Fatalf("после −3%% ожидали Halted, got %+v", gotSt)
	}
	saved := State{Day: dayX, DayStart: 100_000, DayPnL: -0.03, Halted: true,
		HaltReason: "дневной лимит просадки: -3.00% (порог -0%)", OpenPositions: 2}
	e2.SetState(saved)
	// Тот же день к вечеру — база не должна смениться (рестарт не «стирает» просадку).
	st := e2.Update(96_000, dayX.Add(18*time.Hour))
	want = refUpdate(saved, cfg, 96_000, dayX.Add(18*time.Hour))
	assertStateEq(t, "рестарт день", st, want)
	if st.DayStart != 100_000 || !st.Halted {
		t.Fatalf("рестарт в тот же день должен сохранить базу и просадку, got %+v", st)
	}
}

// ---------- CanEnter: решётка (halted/часы/чёрные даты) ----------

func TestAuditCanEnterGrid(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Blackouts = []string{"2026-09-25"} // пятница
	e := New(cfg)
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, MSK) // понедельник
	for min := 0; min < 24*60; min += 40 {
		ts := day.Add(time.Duration(min) * time.Minute)
		want := !cfg.TradeOnGap && MarketOpen(ts) && blackoutOn(cfg.Blackouts, ts) == ""
		if r := e.CanEnter(ts); r.Allow != want {
			t.Errorf("CanEnter(пн %02d:%02d): got=%v want=%v (%s)", ts.Hour(), ts.Minute(), r.Allow, want, r.Reason)
		}
	}
	// Остановленный движок блокирует вход в любые часы.
	e2 := New(cfg)
	e2.Update(100_000, day.Add(10*time.Hour))
	e2.Update(80_000, day.Add(11*time.Hour)) // −20% → halted
	if st := e2.State(); !st.Halted {
		t.Fatalf("ожидали halted, got %+v", st)
	}
	for _, h := range []int{10, 15, 22, 23, 7, 1} {
		ts := day.Add(time.Duration(h) * time.Hour)
		if r := e2.CanEnter(ts); r.Allow {
			t.Errorf("CanEnter при halted (%02d:00) должен быть запрещён: %s", h, r.Reason)
		}
	}
	// Чёрная дата блокирует даже в середине дня.
	black := time.Date(2026, 9, 25, 14, 0, 0, 0, MSK)
	if r := e.CanEnter(black); r.Allow || !strings.Contains(r.Reason, "чёрная дата") {
		t.Errorf("чёрная дата должна блокировать вход, got allow=%v reason=%q", r.Allow, r.Reason)
	}
}
