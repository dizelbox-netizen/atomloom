package edge

// Файл tflong_test.go — Фаза 8.2 аудита: reference-тесты каузального замера на
// старших ТФ. Сеть не используется: проверяется ядро tfFwd (торговые дни,
// направление, «худший путь», нехватка данных), горизонты по ТФ, вердикты с
// дисциплиной (n<30 → «недостаточно данных»; Bonferroni |t|≥3.2) и сюррогат-контроль
// на синтетическом ряде.

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// mkTFSeries — N дней по barsPerDay баров 60м, цена: дрейф drift% на день плюс
// малый шум. Возвращает свечи и (для тестов направления) DayAgg-относительные
// цены закрытия последнего бара каждого дня.
func mkTFSeries(days, barsPerDay int, drift float64, seed int64) []moex.Candle {
	rng := rand.New(rand.NewSource(seed))
	msk := time.FixedZone("MSK", 3*60*60)
	base := time.Date(2023, 1, 2, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	price := 100.0
	for d := 0; d < days; d++ {
		dayStart := base.AddDate(0, 0, d)
		for b := 0; b < barsPerDay; b++ {
			step := 1 + drift/100/float64(barsPerDay) + (rng.NormFloat64()-0.0)*0.001
			open := price
			close := open * step
			high := open
			low := open
			if close > open {
				high, low = close, open
			} else {
				high, low = open, close
			}
			cs = append(cs, moex.Candle{
				Begin: dayStart.Add(time.Duration(b*60) * time.Minute),
				Open:  open, High: high, Low: low, Close: close, Volume: 1000 + rng.Intn(500),
			})
			price = close
		}
	}
	return cs
}

func TestTFLongHorizons(t *testing.T) {
	h60 := TFLongHorizons(60)
	want60 := []TFLongHorizon{{"1д", 1}, {"3д", 3}, {"5д", 5}}
	if len(h60) != len(want60) {
		t.Fatalf("60м: ожидали %d горизонтов, got %d", len(want60), len(h60))
	}
	for i := range want60 {
		if h60[i] != want60[i] {
			t.Fatalf("60м горизонт %d: %+v != %+v", i, h60[i], want60[i])
		}
	}
	h1 := TFLongHorizons(1440)
	want1 := []TFLongHorizon{{"5д", 5}, {"10д", 10}, {"20д", 20}}
	if len(h1) != len(want1) {
		t.Fatalf("1440м: ожидали %d горизонтов, got %d", len(want1), len(h1))
	}
	for i := range want1 {
		if h1[i] != want1[i] {
			t.Fatalf("1440м горизонт %d: %+v != %+v", i, h1[i], want1[i])
		}
	}
}

func TestTFLongFwdByTradingDaysAndNaN(t *testing.T) {
	cs := mkTFSeries(10, 3, 0.5, 1) // 10 дней по 3 бара, дрейф +0.5%/день
	all := toSetCandles(cs)
	dx := indexDays(cs)
	if dx.nDays != 10 {
		t.Fatalf("ожидали 10 торговых дней, got %d", dx.nDays)
	}
	horiz := []TFLongHorizon{{"1д", 1}}
	// Вход в первом баре дня 0: цель — последний бар дня 1 (бар 5).
	fwd, worst := tfFwd(all, dx, 0, 1, horiz)
	if math.IsNaN(fwd[0]) {
		t.Fatal("форвард на 1 торговый день должен быть числом")
	}
	want := (cs[5].Close/cs[0].Close - 1) * 100
	if math.Abs(fwd[0]-want) > 1e-9 {
		t.Fatalf("форвард: got %.6f, ожидали %.6f (по последнему бару дня+1)", fwd[0], want)
	}
	// Худший путь: для лонга = минимум Low внутри (0, 5] → ≤ клоуз-форварду.
	worstWant := 1e18
	for b := 1; b <= 5; b++ {
		if cs[b].Low < worstWant {
			worstWant = cs[b].Low
		}
	}
	worstWant = (worstWant/cs[0].Close - 1) * 100
	if math.Abs(worst[0]-worstWant) > 1e-9 {
		t.Fatalf("worst: got %.6f, ожидали %.6f (минимум Low внутри)", worst[0], worstWant)
	}
	// Нехватка данных: вход в последнем дне → target за историей → NaN.
	fwdN, _ := tfFwd(all, dx, len(cs)-1, 1, horiz)
	if !math.IsNaN(fwdN[0]) {
		t.Fatalf("горизонт за историей обязан дать NaN, got %v", fwdN[0])
	}
}

func TestTFLongDirectionShort(t *testing.T) {
	cs := mkTFSeries(10, 3, -0.5, 2) // медвежий дрейф −0.5%/день
	all := toSetCandles(cs)
	dx := indexDays(cs)
	horiz := []TFLongHorizon{{"1д", 1}}
	fwdLong, _ := tfFwd(all, dx, 0, 1, horiz)   // лонг против падения → минус
	fwdShort, _ := tfFwd(all, dx, 0, -1, horiz) // шорт по тренду → плюс
	if fwdLong[0] >= 0 {
		t.Fatalf("лонг в падении должен дать отрицательный форвард, got %v", fwdLong[0])
	}
	if fwdShort[0] <= 0 {
		t.Fatalf("шорт по падению должен дать положительный форвард, got %v", fwdShort[0])
	}
	// Зеркальность: лонг + шорт на вырожденном ряде без дрейфа дают ~0 относительно.
}

func TestTFLongVerdictsDiscipline(t *testing.T) {
	// Малый n — «недостаточно данных», а не «мёртв»/«живой».
	if v, _ := verdictOf(TFLongStat{N: 10, Mean: -1.0, T: -2.0}); v != "недостаточно данных" {
		t.Fatalf("n<30: got %q, ожидали «недостаточно данных»", v)
	}
	// Сильный значимый эдж → «живой» (со значимостью).
	if v, s := verdictOf(TFLongStat{N: 200, Mean: 0.40, T: 8.0}); v != "живой" || !s {
		t.Fatalf("живой: got %q signif=%v", v, s)
	}
	// Эдж на грани со значимостью → «на грани (значимо, только пассивный вход)».
	if v, _ := verdictOf(TFLongStat{N: 200, Mean: 0.20, T: 6.0}); v != "на грани (значимо, только пассивный вход)" {
		t.Fatalf("на грани: got %q", v)
	}
	// Брутто ≥ 0.30, но |t| < порога — не значимо.
	if v, s := verdictOf(TFLongStat{N: 200, Mean: 0.31, T: 1.0}); s {
		t.Fatalf("малый |t| не должен быть значим: got %q signif=true", v)
	}
}

func TestTFLongSurrogateRandomIsZero(t *testing.T) {
	// Случайный ряд без дрейфа: сюррогат-входы той же частоты должны давать
	// expectancy ≈ 0 (|t| < порога) — методика честна на отсутствии сигнала.
	cs := mkTFSeries(120, 3, 0.0, 7)
	all := toSetCandles(cs)
	dx := indexDays(cs)
	horiz := []TFLongHorizon{{"1д", 1}, {"3д", 3}}
	// «Точки» — случайные (тикер, направление); частота как у реального потока.
	var pts []TFLongPoint
	rng := rand.New(rand.NewSource(11))
	for i := 0; i < 800; i++ {
		dir := 1
		if rng.Intn(2) == 0 {
			dir = -1
		}
		pts = append(pts, TFLongPoint{Ticker: "TEST", Dir: dir})
	}
	ccs := map[string][]strategy.Candle{"TEST": all}
	ddx := map[string]dayIndexer{"TEST": dx}
	sur := SurrogateStat(rand.New(rand.NewSource(42)), ccs, ddx, pts, horiz)
	for h, s := range sur {
		if s.N < MinTFLongN {
			t.Fatalf("сюррогат гист %d: мало точек %d", h, s.N)
		}
		if math.Abs(s.T) >= TFLongTThr {
			t.Fatalf("сюррогат гист %d должен давать |t|<%.1f на случайном ряде, got t=%.2f (методика/тест битые)", h, TFLongTThr, s.T)
		}
	}
}

func toSetCandles(cs []moex.Candle) []strategy.Candle {
	out := make([]strategy.Candle, len(cs))
	for i, c := range cs {
		out[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	return out
}
