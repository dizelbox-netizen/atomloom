package backtest

// Файл basket_swing_test.go — Фаза 8.4 аудита, шаг 2: reference-тесты новых механик
// корзинного бэктеста для свинг-профиля 1440м. Проверяются: горизонт удержания
// MaxHoldBars считается ПЕР-ТИКЕРНЫМ счётчиком баров (глобальный merged-индекс
// рядов всех бумаг в одном дне даёт «20 глобальных баров = 1 календарный день»),
// и внутрибаровая семантика стоп/цель (касание и стопа, и цели в одном баре →
// ХУДШИЙ исход — стоп; гэп мимо уровня исполняется по открытию). Обе механики —
// зеркало 8.3 (SimulateExit), без которого ссылочные цифры фазы 8.4 не совпадали бы.

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// swingHold — стратегия для горизонт-теста: ровно один Buy на 46-м баре, дальше Hold.
type swingHold struct{}

func (swingHold) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 46 {
		return strategy.Buy, ""
	}
	return strategy.Hold, ""
}

// TestBasketMaxHoldBarsPerTicker — горизонт удержания считается от ПЕР-ТИКЕРНОГО
// счётчика баров. На двух бумагах глобальный merged-индекс ряда растёт 2 раза за
// календарный день: при ошибочном глобальном счётчике MaxHoldBars=2 закрыл бы
// позицию на бар раньше (2 глобальных бара = 1 день), а пер-тикерный — держит
// 2 ПОЛНЫХ бара тикера. На монотонном росте пер-тикерный выход даёт заметно
// больший return, чем глобальный (цена выхода 147 против 146 при входе 145).
func TestBasketMaxHoldBarsPerTicker(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	mkOHL := func() []moex.Candle {
		out := make([]moex.Candle, 0, 60)
		for i := 0; i < 60; i++ {
			p := 100.0 + float64(i) // 100..159, плюс 1 за бар
			out = append(out, moex.Candle{Begin: start.AddDate(0, 0, i), Open: p, High: p, Low: p, Close: p, Volume: 1_000_000})
		}
		return out
	}
	stocks := []BasketStock{
		{Ticker: "GAZP", Lot: 1, Candles: mkOHL(), WarmupBars: 5},
		{Ticker: "SBER", Lot: 1, Candles: mkOHL(), WarmupBars: 5},
	}
	// Нулевые издержки, чтобы return был точно (exit−entry)/entry без шума.
	res := RunBasket(swingHold{}, stocks, BasketParams{
		Initial: 1_000_000, Cost: execution.CostModel{}, Risk: risk.DefaultConfig(),
		MinStopPct: 0.01, MaxHoldBars: 2,
	})
	if res.Full.Trades != 2 {
		t.Fatalf("обе бумаги должны закрыться по горизонту (по 1 сделке), got %d", res.Full.Trades)
	}
	for _, tr := range res.Trades {
		// Вход — сигнал на баре 45 (len(prices)=46), исполнение в начале следующего
		// бара по fill цена сигнального бара 145. Пер-тикерный горизонт держит 2
		// бара и закрывает на баре 47 по 147: return = (147−145)/145 ≈ 1.38%.
		// Ошибочный глобальный merged-счётчик закрыл бы на баре 46 по 146: ≈ 0.69%.
		// Порог 1.0% надёжно разделяет оба случая.
		if tr.ReturnPct <= 1.0 {
			t.Fatalf("%s: горизонт обязан держать 2 ПОЛНЫХ бара тикера, return=%.3f%% (глобальный merged-счётчик закрыл бы раньше — баг фазы 8.4)", tr.Ticker, tr.ReturnPct)
		}
	}
}

// swingBuy30 — стратегия для внутрибар-теста: один Buy на 30-м баре, дальше Hold.
type swingBuy30 struct{}

func (swingBuy30) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 30 {
		return strategy.Buy, ""
	}
	return strategy.Hold, ""
}

// TestBasketIntraBarStopTakeWorstOutcome — внутрибаровая семантика стоп/цель
// (IntraBarStopTake): касание и стопа, и цели в одном баре → ХУДШИЙ исход — стоп.
// Сценарий: рост 100+i с плоскими OHLC (как в проходящем тесте горизонта — флет
// с гладкими свечами не даёт входа по волатильности стопа), сигнал Buy на баре 29
// (len=30), исполнение на баре 30 по fill 129 (стоп ≈ 127 от 2·ATR(14)), затем бар
// 35: open 135, low 125 (под стопом = −3.1%) И high 160 (над тейком +24%) → стоп
// обязан сработать раньше цели в одном баре. Без флага (close-основанный выход)
// тот же бар не трогает ни стоп, ни цель — позиция остаётся открытой до конца.
func TestBasketIntraBarStopTakeWorstOutcome(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	mk := func() []moex.Candle {
		out := make([]moex.Candle, 0, 60)
		for i := 0; i < 60; i++ {
			p := 100.0 + float64(i)
			o, c, h, l := p, p, p, p
			if i == 35 { // бар разворота: оба касания в одном баре
				o, c, h, l = 135.0, 140.0, 160.0, 120.0
			}
			out = append(out, moex.Candle{Begin: start.AddDate(0, 0, i), Open: o, High: h, Low: l, Close: c, Volume: 1_000_000})
		}
		return out
	}
	stocks := []BasketStock{{Ticker: "OZON", Lot: 1, Candles: mk(), WarmupBars: 5}}
	base := BasketParams{
		Initial: 1_000_000, Cost: execution.CostModel{}, Risk: risk.DefaultConfig(),
		// Широкий стоп 5%: тейк = 2×стопа = +10% (≈141.9 при входе 129) не перебивается
		// ростом баров 31–34 (high 131–134), а бар 35 пробивает И стоп (low 120 < 122.5),
		// И цель (high 160 ≥ 141.9) — единственный бар с обоими касаниями.
		MinStopPct: 0.05, MaxHoldBars: 60,
	}

	on := RunBasket(swingBuy30{}, stocks, func(p BasketParams) BasketParams { p.IntraBarStopTake = true; return p }(base))
	off := RunBasket(swingBuy30{}, stocks, base)

	if off.Full.Trades != 0 {
		t.Fatalf("без внутрибар-семантики бар с касаниями не должен закрывать позицию (close-основанный выход): сделок %d", off.Full.Trades)
	}
	if on.Full.Trades != 1 {
		t.Fatalf("внутрибар: касание стопа и цели должно закрыть сделку, got %d", on.Full.Trades)
	}
	if on.Trades[0].ReturnPct >= 0 {
		t.Fatalf("касание и стопа, и цели → худший исход (стоп), return=%.3f%% — должно быть убыточно", on.Trades[0].ReturnPct)
	}
	// Убыток — только ширина стопа (open 135 > стоп 122.5 → по стоповой 122.5), а не
	// полный провал к минимуму бара 120: return ≈ (122.5−129)/129 ≈ −5.04% без
	// проскальзывания. Глубже 6% — значит исполнились не по стоповому уровню.
	if on.Trades[0].ReturnPct < -6.0 {
		t.Fatalf("стоповая цена слишком глубокая (не по уровню стопа): return=%.3f%%", on.Trades[0].ReturnPct)
	}
}
