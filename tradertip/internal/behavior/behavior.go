package behavior

// behavior.go — поведенческий слой по ДНЕВНЫМ данным: 10 лет дневных свечей по
// каждой бумаге → измеренные закономерности (гэпы, серии дней, просадки) →
// правила входа для движка. Только ужесточение; каждый вывод подкреплён числом
// событий и стабильностью знака эффекта по третям истории. Бумаги без
// устойчивого поведения честно остаются без правил.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"time"
	"tradertip/internal/durablefile"
)

// Schema — версия формата файла правил.
const Schema = "behavior-v1"

// Bar — дневная свеча.
type Bar struct {
	Date   time.Time `json:"d"`
	Open   float64   `json:"o"`
	High   float64   `json:"h"`
	Low    float64   `json:"l"`
	Close  float64   `json:"c"`
	Volume int       `json:"v"`
}

// GapStat — поведение дня после гэпа открытия (open vs вчерашнее закрытие).
// UpClose — доля дней, закрывшихся ВЫШЕ открытия; Mean — средний ход open→close, %.
type GapStat struct {
	Lo, Hi  float64 `json:"-"` // границы корзины, % (±999 — края)
	N       int     `json:"n"`
	UpClose float64 `json:"upClose"` // 0..1
	Mean    float64 `json:"mean"`    // %, open→close
	Stable  bool    `json:"stable"`  // знак эффекта одинаков во всех третях истории
}

// StreakStat — продолжение серий одинаковых дневных закрытий.
// Continue — доля дней, когда завтра закрылось в направлении серии.
type StreakStat struct {
	K        int     `json:"k"` // длина серии (4 = «4 и более»)
	N        int     `json:"n"`
	Continue float64 `json:"continue"` // 0..1
	Mean     float64 `json:"mean"`     // средний ход следующего дня в направлении серии, %
	Stable   bool    `json:"stable"`
}

// DDStat — поведение после просадки от 20-дневного максимума закрытий.
type DDStat struct {
	Bucket int     `json:"bucket"` // 1: 5–10%, 2: 10–20%, 3: >20%
	N      int     `json:"n"`
	Up5    float64 `json:"up5"`    // доля дней с ростом через 5 торговых дней
	Mean5  float64 `json:"mean5"`  // средний 5-дневный ход, %
	RecMed int     `json:"recMed"` // медиана дней до возврата к максимуму (0 — не восстановился за 60д)
	Stable bool    `json:"stable"`
}

// WeekStat — сводка по дню недели (отчётная, в правила не идёт).
type WeekStat struct {
	Wd   int     `json:"wd"` // 0=пн … 4=пт
	N    int     `json:"n"`
	Mean float64 `json:"mean"` // средняя дневная доходность, %
	Up   float64 `json:"up"`
}

// StockBehavior — поведенческий паспорт бумаги за всю доступную историю.
type StockBehavior struct {
	Ticker    string       `json:"ticker"`
	Days      int          `json:"days"`
	First     time.Time    `json:"first"`
	Last      time.Time    `json:"last"`
	RangeMed  float64      `json:"rangeMed"` // медианный дневной размах (high-low)/close, %
	VolMed    int          `json:"volMed"`   // медианный дневной объём, шт
	ADR       float64      `json:"adr"`      // медианный |ход дня| к предыдущему close, %
	Gaps      []GapStat    `json:"gaps"`
	StreakUp  []StreakStat `json:"streakUp"` // k=1..4 (4 — «4+»)
	StreakDn  []StreakStat `json:"streakDn"`
	Drawdowns []DDStat     `json:"drawdowns"`
	Week      []WeekStat   `json:"week,omitempty"`
	// Momentum — средний P(продолжение) по сериям 2..4: «моментум» / «реверс» / «нейтральная».
	Momentum  float64 `json:"momentum"`
	Character string  `json:"character"`
}

// DayCtx — текущий дневной контекст бумаги на момент решения движка.
type DayCtx struct {
	GapPct float64 // сегодняшний гэп открытия, % (0 — рынок ещё не открылся)
	Streak int     // серия одинаковых дневных закрытий: +k растёт, −k падает
	DDPct  float64 // просадка от 20-дневного максимума закрытий, % (≥0)
}

// Prior — то, что поведенческий слой добавляет к решению движка.
// Только ужесточение: MinScoreAdd ≥ 0 поднимает порог входа, вето блокирует
// направление, статистически проигрышное у этой бумаги.
type Prior struct {
	MinScoreAdd float64 `json:"minScoreAdd,omitempty"`
	VetoLong    bool    `json:"vetoLong,omitempty"`
	VetoShort   bool    `json:"vetoShort,omitempty"`
	Why         string  `json:"why,omitempty"`
}

// Пороги гейтов (дисциплина, единая с tune-контуром).
const (
	minGapN     = 100.0 // событий в корзине гэпа
	minStreakN  = 150.0 // событий в серии
	minDDN      = 60.0  // событий в корзине просадки
	minGapMean  = 0.15  // % — минимальный содержательный эффект гэпа
	minCont     = 0.56  // серия устойчиво продолжается
	ddVetoUp    = 0.40  // в глубокой просадке рост через 5д лишь в 40% — вето лонга
	ddVetoDn    = 0.60  // …или отскок в 60%+ — вето шорта
	scorePerPct = 0.05  // ступень min-score за каждые 0.3% измеренного эффекта
	maxScoreAdd = 0.30  // кап ступеней поведенческого слоя
	stableMinEv = 30    // минимум событий для проверки стабильности по третям
)

// gapBounds — границы корзин гэпов, %.
var gapBounds = []float64{-999, -2, -1, -0.3, 0.3, 1, 2, 999}

func inBucket(x, lo, hi float64) bool { return x >= lo && x < hi }

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// thirdsStable — знак суммарного эффекта одинаков во всех трёх третях хронологии.
func thirdsStable(evs []event) bool {
	if len(evs) < stableMinEv {
		return false
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].d.Before(evs[j].d) })
	sign := 0
	n3 := len(evs) / 3
	for t := 0; t < 3; t++ {
		from, to := t*n3, len(evs)
		if t < 2 {
			to = (t + 1) * n3
		}
		s := 0.0
		for _, e := range evs[from:to] {
			s += e.v
		}
		if s == 0 {
			return false
		}
		st := 1
		if s < 0 {
			st = -1
		}
		if sign == 0 {
			sign = st
		} else if sign != st {
			return false
		}
	}
	return true
}

type event struct {
	d time.Time
	v float64
}

// ── Исследование ──

// gapStats — поведение дня после гэпов открытия.
func gapStats(bars []Bar) []GapStat {
	out := make([]GapStat, 0, len(gapBounds)-1)
	for b := 0; b+1 < len(gapBounds); b++ {
		lo, hi := gapBounds[b], gapBounds[b+1]
		g := GapStat{Lo: lo, Hi: hi}
		var evs []event
		for i := 1; i < len(bars); i++ {
			prev, cur := bars[i-1], bars[i]
			if prev.Close <= 0 || cur.Open <= 0 || cur.Volume == 0 {
				continue
			}
			gap := (cur.Open/prev.Close - 1) * 100
			if !inBucket(gap, lo, hi) {
				continue
			}
			ret := (cur.Close/cur.Open - 1) * 100
			g.N++
			g.Mean += ret
			if cur.Close > cur.Open {
				g.UpClose++
			}
			evs = append(evs, event{cur.Date, ret})
		}
		if g.N == 0 {
			// Корзина пуста — оставляем её в списке (индексы gapBucketIdx должны
			// совпадать с позициями среза).
			out = append(out, g)
			continue
		}
		g.Mean /= float64(g.N)
		g.UpClose /= float64(g.N)
		g.Stable = thirdsStable(evs)
		out = append(out, g)
	}
	return out
}

// streakStats — продолжение серий из k одинаковых дневных закрытий.
func streakStats(bars []Bar, up bool) []StreakStat {
	out := make([]StreakStat, 0, 4)
	for k := 1; k <= 4; k++ {
		st := StreakStat{K: k}
		var evs []event
		streak := 0
		for i := 1; i < len(bars); i++ {
			chg := bars[i].Close - bars[i-1].Close
			if chg > 0 {
				streak = maxi(streak+1, 1)
			} else if chg < 0 {
				streak = mini(streak-1, -1)
			}
			if i+1 >= len(bars) || bars[i+1].Volume == 0 {
				continue
			}
			match := (up && streak >= k) || (!up && streak <= -k)
			if !match || abs(streak) < k {
				continue
			}
			move := (bars[i+1].Close/bars[i].Close - 1) * 100
			if !up {
				move = -move
			}
			st.N++
			st.Mean += move
			if move > 0 {
				st.Continue++
			}
			evs = append(evs, event{bars[i+1].Date, move})
		}
		if st.N == 0 {
			continue
		}
		st.Mean /= float64(st.N)
		st.Continue /= float64(st.N)
		st.Stable = thirdsStable(evs)
		out = append(out, st)
	}
	return out
}

// ddStats — поведение после просадок от 20-дневного максимума (один проход).
func ddStats(bars []Bar) []DDStat {
	type acc struct {
		st   DDStat
		evs  []event
		days []int
	}
	accs := map[int]*acc{1: {}, 2: {}, 3: {}}
	for i := 20; i < len(bars); i++ {
		hi := bars[i].Close
		for j := i - 20; j < i; j++ {
			if bars[j].Close > hi {
				hi = bars[j].Close
			}
		}
		if hi <= 0 || bars[i].Volume == 0 || i+5 >= len(bars) {
			continue
		}
		dd := (1 - bars[i].Close/hi) * 100
		bucket := 0
		switch {
		case dd >= 5 && dd < 10:
			bucket = 1
		case dd >= 10 && dd < 20:
			bucket = 2
		case dd >= 20:
			bucket = 3
		}
		if bucket == 0 {
			continue
		}
		a := accs[bucket]
		fwd := (bars[i+5].Close/bars[i].Close - 1) * 100
		a.st.N++
		a.st.Mean5 += fwd
		if fwd > 0 {
			a.st.Up5++
		}
		a.evs = append(a.evs, event{bars[i].Date, fwd})
		limit := mini(i+60, len(bars))
		for j := i + 1; j < limit; j++ {
			if bars[j].Close >= hi {
				a.days = append(a.days, j-i)
				break
			}
		}
	}
	out := make([]DDStat, 0, 3)
	for b := 1; b <= 3; b++ {
		a := accs[b]
		if a.st.N == 0 {
			continue
		}
		a.st.Bucket = b
		a.st.Mean5 /= float64(a.st.N)
		a.st.Up5 /= float64(a.st.N)
		a.st.Stable = thirdsStable(a.evs)
		if len(a.days) > 0 {
			sort.Ints(a.days)
			a.st.RecMed = a.days[len(a.days)/2]
		}
		out = append(out, a.st)
	}
	return out
}

// weekStats — день недели (отчёт).
func weekStats(bars []Bar) []WeekStat {
	sum := make([]float64, 5)
	up := make([]float64, 5)
	n := make([]int, 5)
	for i := 1; i < len(bars); i++ {
		if bars[i-1].Close <= 0 || bars[i].Volume == 0 {
			continue
		}
		wd := int(bars[i].Date.Weekday())
		if wd == 0 || wd == 6 {
			continue
		}
		r := (bars[i].Close/bars[i-1].Close - 1) * 100
		n[wd-1]++
		sum[wd-1] += r
		if r > 0 {
			up[wd-1]++
		}
	}
	out := make([]WeekStat, 0, 5)
	for wd := 0; wd < 5; wd++ {
		if n[wd] == 0 {
			continue
		}
		out = append(out, WeekStat{Wd: wd, N: n[wd], Mean: sum[wd] / float64(n[wd]), Up: up[wd] / float64(n[wd])})
	}
	return out
}

// Study — полный поведенческий паспорт бумаги по её дневным барам (nil — данных мало).
func Study(ticker string, bars []Bar) *StockBehavior {
	if len(bars) < MinStudyDays {
		return nil
	}
	sb := &StockBehavior{
		Ticker:    ticker,
		Days:      len(bars),
		First:     bars[0].Date,
		Last:      bars[len(bars)-1].Date,
		Gaps:      gapStats(bars),
		StreakUp:  streakStats(bars, true),
		StreakDn:  streakStats(bars, false),
		Drawdowns: ddStats(bars),
		Week:      weekStats(bars),
	}
	var ranges, adrs []float64
	var vols []int
	for i := 1; i < len(bars); i++ {
		if bars[i].Volume == 0 || bars[i].Close <= 0 {
			continue
		}
		ranges = append(ranges, (bars[i].High-bars[i].Low)/bars[i].Close*100)
		vols = append(vols, bars[i].Volume)
		if bars[i-1].Close > 0 {
			adrs = append(adrs, absF((bars[i].Close/bars[i-1].Close-1)*100))
		}
	}
	if len(ranges) > 0 {
		sort.Float64s(ranges)
		sb.RangeMed = ranges[len(ranges)/2]
		sort.Float64s(adrs)
		sb.ADR = adrs[len(adrs)/2]
		sort.Ints(vols)
		sb.VolMed = vols[len(vols)/2]
	}
	var conts []float64
	for _, arr := range [][]StreakStat{sb.StreakUp, sb.StreakDn} {
		for _, st := range arr {
			if st.K >= 2 && st.N >= 100 {
				conts = append(conts, st.Continue)
			}
		}
	}
	if len(conts) > 0 {
		s := 0.0
		for _, c := range conts {
			s += c
		}
		sb.Momentum = s / float64(len(conts))
		switch {
		case sb.Momentum >= 0.56:
			sb.Character = "моментум"
		case sb.Momentum <= 0.45:
			sb.Character = "реверс"
		default:
			sb.Character = "нейтральная"
		}
	} else {
		sb.Character = "мало данных"
	}
	return sb
}

// ── Prior для движка ──

// gapBucketIdx — индекс корзины по величине гэпа.
func gapBucketIdx(gapPct float64) int {
	for b := 0; b+1 < len(gapBounds); b++ {
		if inBucket(gapPct, gapBounds[b], gapBounds[b+1]) {
			return b
		}
	}
	return -1
}

// ddBucketIdx — индекс корзины просадки.
func ddBucketIdx(ddPct float64) int {
	switch {
	case ddPct >= 20:
		return 3
	case ddPct >= 10:
		return 2
	case ddPct >= 5:
		return 1
	}
	return 0
}

func clampAdd(v float64) float64 {
	if v > maxScoreAdd {
		return maxScoreAdd
	}
	if v < 0 {
		return 0
	}
	return v
}

// Prior — поведенческий prior для текущего контекста. Порядок проверки:
// гэп → серия дней → просадка (первое сработавшее правило возвращает результат).
func (sb *StockBehavior) Prior(ctx DayCtx) Prior {
	// 1) Гэп: измеренная реакция дня на гэп (вход ПРОТИВ измеренного хода — ужесточение).
	if ctx.GapPct != 0 {
		if b := gapBucketIdx(ctx.GapPct); b >= 0 && b < len(sb.Gaps) {
			g := sb.Gaps[b]
			if float64(g.N) >= minGapN && g.Stable {
				adverse := 0.0
				if ctx.GapPct > 0 && g.Mean < -minGapMean {
					adverse = -g.Mean
				}
				if ctx.GapPct < 0 && g.Mean > minGapMean {
					adverse = g.Mean
				}
				if adverse > 0 {
					p := Prior{MinScoreAdd: clampAdd(adverse / 0.3 * scorePerPct * 3)}
					if (ctx.GapPct > 0 && g.UpClose < 0.35) || (ctx.GapPct < 0 && g.UpClose > 0.65) {
						p.Why = fmt.Sprintf("гэп %+.1f%%: день закрывается против входа в %d%% из %d случаев",
							ctx.GapPct, int(g.UpClose*100), g.N)
					} else {
						p.Why = fmt.Sprintf("гэп %+.1f%%: средний ход против %.2f%% (n=%d)",
							ctx.GapPct, adverse, g.N)
					}
					return p
				}
			}
		}
	}
	// 2) Серия дней: вход против устойчивой серии — ужесточение, при сильной серии — вето.
	if ctx.Streak != 0 {
		up := ctx.Streak > 0
		k := int(absF(float64(ctx.Streak)))
		if k > 4 {
			k = 4
		}
		arr := sb.StreakDn
		if up {
			arr = sb.StreakUp
		}
		for _, st := range arr {
			if st.K != k {
				continue
			}
			if float64(st.N) >= minStreakN && st.Stable && st.Continue >= minCont {
				add := clampAdd((st.Continue - 0.5) * 12 * scorePerPct)
				if add > 0 {
					return Prior{
						MinScoreAdd: add,
						VetoShort:   up && st.Continue >= 0.60,
						VetoLong:    !up && st.Continue >= 0.60,
						Why: fmt.Sprintf("серия %d дн: продолжение в %d%% (n=%d)",
							int(absF(float64(ctx.Streak))), int(st.Continue*100), st.N),
					}
				}
			}
		}
	}
	// 3) Просадка: бумага в глубокой просадке без отскока — вето лонга (нож);
	// устойчивый отскок — вето шорта.
	if ctx.DDPct >= 5 {
		if b := ddBucketIdx(ctx.DDPct); b > 0 {
			for _, dd := range sb.Drawdowns {
				if dd.Bucket != b {
					continue
				}
				if float64(dd.N) >= minDDN && dd.Stable {
					if dd.Up5 <= ddVetoUp {
						return Prior{VetoLong: true,
							Why: fmt.Sprintf("просадка %.0f%%: рост через 5д лишь в %d%% (n=%d, мед. возврат %dд)",
								ctx.DDPct, int(dd.Up5*100), dd.N, dd.RecMed)}
					}
					if dd.Up5 >= ddVetoDn {
						return Prior{VetoShort: true,
							Why: fmt.Sprintf("просадка %.0f%%: отскок в %d%% случаев (n=%d)",
								ctx.DDPct, int(dd.Up5*100), dd.N)}
					}
				}
			}
		}
	}
	return Prior{}
}

// ── Файл правил ──

// File — формат data/behavior/stock-behavior.json.
type File struct {
	Schema  string                    `json:"schema"`
	Built   time.Time                 `json:"built"`
	Days    int                       `json:"days"`
	Tickers map[string]*StockBehavior `json:"tickers"`
}

// Save пишет файл правил.
func Save(dir string, f *File) error {
	raw, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	if _, _, err := DecodeSource(raw, time.Now()); err != nil {
		return err
	}
	parent, err := studySafePath(dir, true)
	if err != nil {
		return err
	}
	return durablefile.Write(filepath.Join(parent, "stock-behavior.json"), raw, 0600)
}

// Load is the compatibility optional-reader API. Execution startup uses
// ReadSource directly so missing/unsafe/invalid cannot silently disable it.
func Load(dir string) *File {
	f, _, err := ReadSource(dir, time.Now())
	if err != nil {
		return nil
	}
	return f
}

// mini/maxi — совместимость с Go < 1.21.
func mini(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxi(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// abs — модуль целого.
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
