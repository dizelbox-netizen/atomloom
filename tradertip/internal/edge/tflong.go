package edge

// Файл tflong.go — Фаза 8.2 аудита: проверка сигнального слоя на СТАРШИХ
// таймфреймах (60м и 1440м) на длинной истории. Гипотеза фазы: на 5-минутках
// устойчивого края нет (издержки постоянны, средний ход на сделку мал), а на
// 60м/1440м ход на сделку больше — возможно, эдж есть даже у этого класса
// сигналов. Здесь — каузальный замер «стратегия × ТФ × горизонт в ТОРГОВЫХ
// ДНЯХ»: вход по закрытию сигнального бара, доходность по закрытию последнего
// бара горизонта (и отдельной колонкой — «по худшему пути» внутри горизонта,
// как если бы позицию выбило по экстремуму). Никаких порогов входа и гейтов
// (они «портят» выборку, как в фазе 1). Дисциплина:
//   - n < MinTFLongN (30) → вердикт «недостаточно данных», а не «сигнал плохой»;
//   - поправка на множественные сравнения: 12 стратегий × 2 ТФ × 3 горизонта =
//     36 проверок → Bonferroni p < 0.05/36 ≈ 0.0014, эквивалентно |t| > 3.2
//     (TFLongTThr) — указывается в каждом отчёте;
//   - сюррогат-контроль: те же точки со СДВИНУТЫМИ датами (частота сохранена) —
//     если методика на случайных входах даёт «живой» эдж, она битая.
// Артефакт — EDGE-TF.md (корень) + data/edge/edge-tf.json (см. edge_tf_cli.go).

import (
	"math"
	"math/rand"
	"sort"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Вердикт по брутто-эджу на сделку (%): совпадает с фазой 1 (пороги осмыслены
// только на положительном брутто), издержки — модель internal/execution (~0.3%
// агрессивный круг).
const (
	MinTFLongN = 30 // минимум срабатываний для вердикта; меньше — «недостаточно данных»

	// TFLongTThr — порог |t| критический с поправкой Бонферрони на 36 проверок
	// (12 стратегий × 2 ТФ × 3 горизонта): p < 0.05/36 ≈ 0.0014 ⇒ |t| > 3.2.
	// Пороговое значение 3.2 (а не 3.29) — округление в сторону, объявляется в
	// шапке отчёта, чтобы читатель знал, какой порог применялся.
	TFLongTThr = 3.2
)

// TFLongHorizon — один горизонт замера: имя и число ТОРГОВЫХ дней.
type TFLongHorizon struct {
	Name string `json:"name"`
	Days int    `json:"days"`
}

// TFLongHorizons — горизонты по ТФ из ТЗ: дневной ТФ — долгие горизонты.
func TFLongHorizons(stepMins int) []TFLongHorizon {
	if stepMins == 60 {
		return []TFLongHorizon{{Name: "1д", Days: 1}, {Name: "3д", Days: 3}, {Name: "5д", Days: 5}}
	}
	return []TFLongHorizon{{Name: "5д", Days: 5}, {Name: "10д", Days: 10}, {Name: "20д", Days: 20}} // 1440м
}

// TFLongPoint — точка срабатывания стратегии с форвардами по горизонтам.
type TFLongPoint struct {
	Ticker string    `json:"ticker"`
	Day    string    `json:"day"` // календарный день входа (МСК)
	Strat  string    `json:"strat"`
	Dir    int       `json:"dir"`   // +1 лонг, −1 шорт
	Bar    int       `json:"bar"`   // индекс бара входа в срезе бумаги (для симуляции выхода, фаза 8.3)
	Fwd    []float64 `json:"fwd"`   // % по закрытию бара горизонта (по каждому горизонту)
	Worst  []float64 `json:"worst"` // % по худшей точке пути внутри горизонта
}

// dayIndexer — карта баров к их порядковому дню (нужен форвардам по дням).
type dayIndexer struct {
	dayByBar []int // бар → индекс торгового дня
	lastOf   []int // день → последний бар этого дня
	nDays    int
}

// indexDays — строит dayIndexer по свечам (день = дата в МСК).
func indexDays(cs []moex.Candle) dayIndexer {
	msk := time.FixedZone("MSK", 3*60*60)
	d := dayIndexer{dayByBar: make([]int, len(cs)), lastOf: make([]int, 0, 512)}
	prev := ""
	for i, c := range cs {
		k := c.Begin.In(msk).Format("2006-01-02")
		if k != prev {
			prev = k
			d.lastOf = append(d.lastOf, i) // placeholder: перезапишем последним баром
		}
		d.dayByBar[i] = len(d.lastOf) - 1
		d.lastOf[len(d.lastOf)-1] = i // последний бар текущего дня
	}
	d.nDays = len(d.lastOf)
	return d
}

// tfFwd — форварды входа в баре i на все горизонты (по торговым дням) и
// «худший путь» внутри каждого горизонта. Возвращает NaN, где данных мало.
//
// Доходность — по закрытию последнего бара дня-цели; «худший путь» — экстремум
// (минимум Low для лонга / максимум High для шорта) среди баров строго после
// входа и до бара горизонта включительно — «если бы позицию выбило по худшей
// точке пути». Каузально: только прошлые бары входа + будущие, известные к
// моменту расчёта форварда (это, как и в фазе 1, посмертный замер, lookahead
// тут не участвует).
func tfFwd(cs []strategy.Candle, dx dayIndexer, i, dir int, horiz []TFLongHorizon) (fwd, worst []float64) {
	fwd = make([]float64, len(horiz))
	worst = make([]float64, len(horiz))
	entry := cs[i].Close
	for h, hv := range horiz {
		target := dx.dayByBar[i] + hv.Days
		if target >= dx.nDays {
			fwd[h] = math.NaN()
			worst[h] = math.NaN()
			continue
		}
		j := dx.lastOf[target]
		if j < 0 || j >= len(cs) || cs[j].Close <= 0 || entry <= 0 {
			fwd[h] = math.NaN()
			worst[h] = math.NaN()
			continue
		}
		fwd[h] = float64(dir) * (cs[j].Close/entry - 1) * 100
		// Худший путь внутри (i, j].
		ext := cs[i+1].Low
		if dir < 0 {
			ext = cs[i+1].High
		}
		for b := i + 1; b <= j; b++ {
			if dir > 0 {
				if cs[b].Low < ext {
					ext = cs[b].Low
				}
			} else if cs[b].High > ext {
				ext = cs[b].High
			}
		}
		worst[h] = float64(dir) * (ext/entry - 1) * 100
	}
	return fwd, worst
}

// CollectTFLong — точки срабатываний стратегий на свечах (те же сигналы на
// скользящем окне, что CollectStock), но с форвардами по торговым дням.
// Горизонт задаётся парами (имя, число ТОРГОВЫХ дней) — эмулирует
// «+N календарных торговых дней» независимо от числа баров в дне (утренняя/
// вечерняя сессии): цель — последний бар дня dayIdx+N.
func CollectTFLong(in StockInput, stepMins, evalWindow int, horiz []TFLongHorizon) []TFLongPoint {
	n := len(in.Candles)
	if n < 30 {
		return nil
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	all := make([]strategy.Candle, n)
	for i, c := range in.Candles {
		all[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	dx := indexDays(in.Candles)
	dayKey := make([]string, n)
	msk := time.FixedZone("MSK", 3*60*60)
	for i, c := range in.Candles {
		dayKey[i] = c.Begin.In(msk).Format("2006-01-02")
	}
	var pts []TFLongPoint
	for i := 30; i < n; i++ {
		win := all[:i+1]
		if evalWindow > 0 && len(win) > evalWindow {
			win = win[len(win)-evalWindow:]
		}
		rs := set.EvaluateAll(win)
		for _, r := range rs {
			if !r.Fired || r.Signal == strategy.Hold {
				continue
			}
			dir := 1
			if r.Signal == strategy.Sell {
				dir = -1
			}
			fwd, worst := tfFwd(all, dx, i, dir, horiz)
			p := TFLongPoint{Ticker: in.Ticker, Day: dayKey[i], Strat: r.Name, Dir: dir, Bar: i, Fwd: fwd, Worst: worst}
			pts = append(pts, p)
		}
	}
	return pts
}

// TFLongStat — статистика выборки форвардов по одному горизонту.
type TFLongStat struct {
	N      int     `json:"n"`
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	Pct    float64 `json:"pct"` // доля положительных, %
	T      float64 `json:"t"`
}

// tfStatOf — статистика по значениям (уже с направлением; NaN отбрасываются).
func tfStatOf(vals []float64) TFLongStat {
	var clean []float64
	for _, v := range vals {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			clean = append(clean, v)
		}
	}
	st := TFLongStat{N: len(clean)}
	if len(clean) == 0 {
		return st
	}
	var sum, sumSq float64
	wins := 0
	sorted := make([]float64, len(clean))
	copy(sorted, clean)
	sort.Float64s(sorted)
	for _, v := range clean {
		sum += v
		sumSq += v * v
		if v > 0 {
			wins++
		}
	}
	st.Mean = sum / float64(len(clean))
	st.Median = sorted[len(sorted)/2]
	st.Pct = float64(wins) / float64(len(clean)) * 100
	if len(clean) > 1 {
		variance := (sumSq - sum*sum/float64(len(clean))) / float64(len(clean)-1)
		if variance > 0 {
			st.T = st.Mean / math.Sqrt(variance/float64(len(clean)))
		}
	}
	return st
}

// TFLongRow — строка таблицы «стратегия × ТФ × горизонт».
type TFLongRow struct {
	Strat    string     `json:"strat"`
	TF       int        `json:"tf"`
	Horizon  string     `json:"horizon"`
	Close    TFLongStat `json:"fwdClose"` // по закрытию бара горизонта (брутто)
	Worst    TFLongStat `json:"fwdWorst"` // по худшей точке пути
	Bench    float64    `json:"bench"`    // рыночная база того же горизонта, % (сюррогат)
	CostAggr float64    `json:"costAggr"`
	CostPass float64    `json:"costPass"`
	NetAggr  float64    `json:"netAggr"` // (Close.Mean − Bench) − издержки
	NetPass  float64    `json:"netPass"`
	Verdict  string     `json:"verdict"`
	Signif   bool       `json:"signif"` // |t| ≥ TFLongTThr (значимо с Bonferroni)
}

// verdictOf — вердикт строки по БРУТТО-эджу: сначала недостаточность данных,
// потом порог эджа; «живой» дополнительно требует значимости |t| ≥ TFLongTThr.
// Используется в тестах и для сюррогата; для боевых строк — verdictOfClean
// (эдж относительно рыночной базы, чтобы дрейф длинного горизонта не был
// принят за эдж стратегии — требование сюррогат-контроля ТЗ).
func verdictOf(st TFLongStat) (string, bool) {
	return verdictOfClean(st, 0)
}

// verdictOfClean — вердикт строки по ЧИСТОМУ эджу: clean = Mean − bench, где
// bench — среднее случайного входа той же частоты/направлений на том же
// горизонте (сюррогат). На длинных горизонтах сюррогат ненулевой (рыночный
// дрейф) — эдж стратегии это превышение над ним, а не абсолютная доходность.
func verdictOfClean(st TFLongStat, bench float64) (string, bool) {
	if st.N < MinTFLongN {
		return "недостаточно данных", false
	}
	signif := math.Abs(st.T) >= TFLongTThr
	clean := st.Mean - bench
	switch {
	case clean < VerdictDead:
		return "мёртв", signif
	case clean < VerdictLiving:
		if signif {
			return "на грани (значимо, только пассивный вход)", signif
		}
		return "на грани", signif
	default:
		if signif {
			return "живой", signif
		}
		return "живой (без Bonferroni)", signif
	}
}

// BuildTFLong — таблица «стратегия × ТФ × горизонт» со статистикой и вердиктами.
// Вердикт всегда по «по закрытию» (основной критерий ТЗ), колонка Worst даётся
// информационно; при оценке эджа вычитается рыночная база bench[h] (сюррогат)
// — дрейф случайного входа на горизонте не считается эджем стратегии.
func BuildTFLong(pts []TFLongPoint, tf int, horiz []TFLongHorizon, costs Costs, bench []TFLongStat) []TFLongRow {
	costA := costs.AggressiveRoundTripPct()
	costP := costs.PassiveEntryRoundTripPct()
	by := map[string]map[int][]TFLongPoint{}
	var stratOrder []string
	for _, p := range pts {
		if _, ok := by[p.Strat]; !ok {
			by[p.Strat] = map[int][]TFLongPoint{}
			stratOrder = append(stratOrder, p.Strat)
		}
		by[p.Strat][p.Dir] = append(by[p.Strat][p.Dir], p) // и лонг, и шорт — направлены уже
	}
	_ = stratOrder // направление уже в форвардах; группируем по стратегии
	sort.Strings(stratOrder)
	// Соберём по стратегии все точки (лонг+шорт) — направление в самих форвардах.
	agg := map[string][]TFLongPoint{}
	for _, s := range stratOrder {
		for _, list := range by[s] {
			agg[s] = append(agg[s], list...)
		}
	}
	var rows []TFLongRow
	for _, s := range stratOrder {
		for h := range horiz {
			var closeV, worstV []float64
			for _, p := range agg[s] {
				if h < len(p.Fwd) {
					closeV = append(closeV, p.Fwd[h])
					worstV = append(worstV, p.Worst[h])
				}
			}
			if len(closeV) == 0 {
				continue
			}
			cs := tfStatOf(closeV)
			benchVal := 0.0
			if h < len(bench) {
				benchVal = bench[h].Mean
			}
			clean := cs.Mean - benchVal
			verdict, signif := verdictOfClean(cs, benchVal)
			rows = append(rows, TFLongRow{
				Strat: s, TF: tf, Horizon: horiz[h].Name,
				Close: cs, Worst: tfStatOf(worstV), Bench: benchVal,
				CostAggr: costA, CostPass: costP,
				NetAggr: clean - costA, NetPass: clean - costP,
				Verdict: verdict, Signif: signif,
			})
		}
	}
	return rows
}

// TFLongByKey — срез ожидания по ключу на горизонте h (для разбивок: тикер/год).
type TFLongByKey struct {
	Key  string     `json:"key"`
	Stat TFLongStat `json:"stat"`
}

// BreakdownTFLong — expectancy по ключу на заданном горизонте.
func BreakdownTFLong(pts []TFLongPoint, h int, key func(TFLongPoint) string) []TFLongByKey {
	agg := map[string][]float64{}
	for _, p := range pts {
		if p.Day == "" {
			continue
		}
		if h >= len(p.Fwd) || math.IsNaN(p.Fwd[h]) {
			continue
		}
		agg[key(p)] = append(agg[key(p)], p.Fwd[h])
	}
	var out []TFLongByKey
	for k, vals := range agg {
		st := tfStatOf(vals)
		out = append(out, TFLongByKey{Key: k, Stat: st})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Stat.Mean > out[j].Stat.Mean })
	return out
}

// SurrogateStat — сюррогат-контроль методики: рандомизированные входы той же
// частоты. Возвращает статистику по каждому горизонту (по ВСЕЙ выборке,
// направленный знак: лонг/шорт сохраняется из реальной точки).
//
// Идея: для каждой реальной точки тикера стартовый бар переставляется на
// случайный бар ЭТОЙ ЖЕ бумаги (равновероятно по всем допустимым барам),
// форварды считаются той же функцией tfFwd — частота срабатываний сохранена,
// но входы ничем не предсказаны. Если методика честна, expectancy ≈ 0
// (|t| < TFLongTThr на каждом горизонте); иначе — чинить методику.
func SurrogateStat(rng *rand.Rand, cs map[string][]strategy.Candle, days map[string]dayIndexer, pts []TFLongPoint, horiz []TFLongHorizon) []TFLongStat {
	// Соберём входы по тикерам и допустимые стартовые бары.
	type cand struct {
		ticker string
		dir    int
	}
	agg := map[string][]cand{}
	byTk := map[string][]int{} // тикер → допустимые старты (бары с horizon-данными)
	for _, p := range pts {
		agg[p.Ticker] = append(agg[p.Ticker], cand{p.Ticker, p.Dir})
	}
	for tk, csx := range cs {
		dx := days[tk]
		for i := 30; i < len(csx); i++ {
			// допустим, если хватает данных на последний (самый длинный) горизонт
			maxDays := horiz[len(horiz)-1].Days
			if dx.dayByBar[i] >= dx.nDays || dx.dayByBar[i]+maxDays < dx.nDays {
				byTk[tk] = append(byTk[tk], i)
			}
		}
	}
	if len(byTk) == 0 {
		return nil
	}
	// Детерминизм: обход по отсортированным ключам — иначе рандомизированный
	// порядок итерации map менял последовательность rand-индексов между
	// прогонами и пограничные вердикты «плавали».
	acc := make([][]float64, len(horiz))
	tickers := make([]string, 0, len(agg))
	for tk := range agg {
		tickers = append(tickers, tk)
	}
	sort.Strings(tickers)
	for _, tk := range tickers {
		in := agg[tk]
		startPool := byTk[in[0].ticker]
		if len(startPool) == 0 {
			continue
		}
		for _, e := range in {
			i := startPool[rng.Intn(len(startPool))]
			fwd, _ := tfFwd(cs[e.ticker], days[e.ticker], i, e.dir, horiz)
			for h, v := range fwd {
				if !math.IsNaN(v) {
					acc[h] = append(acc[h], v)
				}
			}
		}
	}
	out := make([]TFLongStat, len(horiz))
	for h := range horiz {
		out[h] = tfStatOf(acc[h])
	}
	return out
}

// SurrogateFor — сюррогат-контроль для пакета main: принимает свечи MOEX как
// есть и строит внутренние карты (стратегию/дни) сам. См. SurrogateStat.
func SurrogateFor(rng *rand.Rand, candles map[string][]moex.Candle, pts []TFLongPoint, horiz []TFLongHorizon) []TFLongStat {
	cs := map[string][]strategy.Candle{}
	days := map[string]dayIndexer{}
	for tk, cx := range candles {
		cs[tk] = toStratCandles(cx)
		days[tk] = indexDays(cx)
	}
	return SurrogateStat(rng, cs, days, pts, horiz)
}

// toStratCandles — свечи MOEX в представление стратегий (как в CollectTFLong).
func toStratCandles(cs []moex.Candle) []strategy.Candle {
	out := make([]strategy.Candle, len(cs))
	for i, c := range cs {
		out[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	return out
}

// FlattenPts — сводка по всем точкам (число сигналов по стратегиям, для шапки).
func FlattenPts(pts []TFLongPoint) map[string]int {
	out := map[string]int{}
	for _, p := range pts {
		out[p.Strat]++
	}
	return out
}
