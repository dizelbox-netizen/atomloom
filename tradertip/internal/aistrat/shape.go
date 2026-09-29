package aistrat

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// shape.go — профиль «типичного» внутридневного движения акции (shape prior).
//
// Одношаговая нейросеть прогноза (forecast_net) почти не имеет edge над random walk
// на скользящем шаге (см. hold-out: val MSE ≈ random-walk MSE), поэтому опираться на
// её дрейф для реалистичного графика нельзя — линия вырождается в шум вокруг плоской
// последней цены. Вместо этого строим СТАТИСТИЧЕСКИЙ ПРОФИЛЬ характерной траектории
// тикера по его же истории за последние cfg.Shape.Days торговых дней (учёт прошлых
// дней и недель, «общий вид поведения акции»), отдельно по дням недели.
//
// Прогноз = остаток этого типичного пути от текущей точки + текущий моментум и наклон
// EMA (живые показатели движения, см. EMA10/EMA30 по балам дня) + шум с толстыми
// хвостами и кластерами волатильности в масштабе реализованной волатильности бумаги.
// График повторяет характерный для акции рисунок дня (утренний ход, обеденное
// затишье, вечерний дрейф), а не бессмысленно «прыгает» вокруг последней цены.

const (
	shapeMaxLog = 0.5 // защитный кламп лог-сдвига (как у fnetMaxLogRet)
	// shapeOUMu — скорость возврата шумового отклонения к ожидаемому профилю дня.
	// Сам по себе dev — реалистичный «рельеф» (холмы/доли) вокруг профиля, но при малом
	// возврате он «паркует» всю линию на смещённом уровне: установившаяся дисперсия ≈
	// σ²/(µ(2−µ)) и при µ=0.1 отклонение уровня выходит ~2.3×шум («поведение коррелирует,
	// а цена стоит не на том уровне»). µ=0.3 вдвое-втрое плотнее держит уровень у профиля,
	// холмы же сохраняет — они от детерминированного пути + высокочастотной текстурой.
	shapeOUMu      = 0.3
	shapeMomentumN = 5  // сколько последних анализ-баров формируют текущий моментум
	shapeEmaFast   = 10 // быстрая EMA (сравнение с 30 — наклон/моментум)
	shapeEmaSlow   = 30 // медленная EMA
)

// shapeProfile — «типичный» рисунок дня тикера в лог-пространстве от открытия.
// mean/sigma — по-бакетное среднее и разброс лог(цена/открытие) по истории; отдельно
// по дням недели (wMean/wSigma), если дней конкретного дня недели достаточно.
type shapeProfile struct {
	ticker string
	step   int // минуты на бакет (cfg.AnalysisIntervalMin)
	nb     int // число бакетов = 1440/step
	nDays  int
	mean   []float64
	sigma  []float64
	dow    [7]bool // есть ли достаточный профиль конкретного дня недели
	wMean  [7][]float64
	wSigma [7][]float64
}

// dayL — один исторический день тикера (анализ-бары анализа-шага).
type dayL struct {
	date   time.Time
	dow    time.Weekday
	closes []float64
	mins   []int
}

// ---- накопление и финализация по-бакетных статистик ----

type shapAcc struct {
	sum, sumsq []float64
	n          []int
}

func newShapAcc(nb int) *shapAcc {
	return &shapAcc{
		sum:   make([]float64, nb),
		sumsq: make([]float64, nb),
		n:     make([]int, nb),
	}
}

func (a *shapAcc) add(idx int, l float64) {
	if idx < 0 || idx >= len(a.sum) {
		return
	}
	a.sum[idx] += l
	a.sumsq[idx] += l * l
	a.n[idx]++
}

// finalize возвращает сглаженные mean/sigma с forward-fill по пустым бакетам
// (до открытия рынка — ноль; после последнего бара — перенос последнего значения).
func (a *shapAcc) finalize(smooth int) (mean, sigma []float64) {
	nb := len(a.n)
	mean = make([]float64, nb)
	sigma = make([]float64, nb)
	lastM, lastS := 0.0, 0.0
	for i := 0; i < nb; i++ {
		if a.n[i] > 0 {
			m := a.sum[i] / float64(a.n[i])
			s := 0.0
			if v := a.sumsq[i]/float64(a.n[i]) - m*m; v > 0 {
				s = math.Sqrt(v)
			}
			mean[i], sigma[i], lastM, lastS = m, s, m, s
		} else {
			mean[i], sigma[i] = lastM, lastS // перенос последнего значения / 0 до открытия
		}
	}
	// простое скользящее среднее сглаживание по времени суток
	if smooth > 1 {
		sm := make([]float64, nb)
		ss := make([]float64, nb)
		for i := 0; i < nb; i++ {
			lo, hi := i-smooth/2, i+smooth/2
			if lo < 0 {
				lo = 0
			}
			if hi >= nb {
				hi = nb - 1
			}
			var smv, ssv, c float64
			for j := lo; j <= hi; j++ {
				smv += mean[j]
				ssv += sigma[j]
				c++
			}
			if c > 0 {
				sm[i], ss[i] = smv/c, ssv/c
			}
		}
		mean, sigma = sm, ss
	}
	return mean, sigma
}

// ---- сборка профиля из списка дней ----

func buildShapeProfile(ticker string, days []dayL, step, smooth, weekMin int) *shapeProfile {
	if step < 1 {
		step = 1
	}
	if weekMin < 1 {
		weekMin = 3
	}
	nb := 1440 / step
	all := newShapAcc(nb)
	var week [7]*shapAcc
	weekCount := [7]int{}
	for _, d := range days {
		if len(d.closes) < 2 {
			continue
		}
		open := d.closes[0]
		if open <= 0 {
			continue
		}
		w := int(d.dow)
		if week[w] == nil {
			week[w] = newShapAcc(nb)
		}
		weekCount[w]++
		for i, c := range d.closes {
			if c <= 0 {
				continue
			}
			idx := d.mins[i] / step
			l := math.Log(c / open)
			all.add(idx, l)
			week[w].add(idx, l)
		}
	}
	sp := &shapeProfile{ticker: ticker, step: step, nb: nb, nDays: len(days)}
	sp.mean, sp.sigma = all.finalize(smooth)
	for w := 0; w < 7; w++ {
		if week[w] != nil && weekCount[w] >= weekMin {
			sp.wMean[w], sp.wSigma[w] = week[w].finalize(smooth)
			sp.dow[w] = true
		}
	}
	return sp
}

// meanSigma выбирает массив профиля: по дню недели, если он достаточен, иначе общий.
func (sp *shapeProfile) meanSigma(dow time.Weekday) (mean, sigma []float64) {
	w := int(dow)
	if sp.dow[w] {
		return sp.wMean[w], sp.wSigma[w]
	}
	return sp.mean, sp.sigma
}

// meanAt/sigmaAt — значения в бакете минуты (с клампом «после последнего бара»).
func (sp *shapeProfile) meanAt(mean []float64, idx int) float64 {
	if idx < 0 {
		return 0
	}
	if idx >= sp.nb {
		idx = sp.nb - 1
	}
	return mean[idx]
}

// ---- чтение истории из raw и пересборка профилей ----

// refreshShapes пересобирает профили по всем тикерам raw за последние cfg.Shape.Days
// торговых дней. Текущий (незакрытый) день исключается, чтобы в прогноз не попадал
// сам прогнозируемый день (утечка). Вызывается при Open и после CloseDay.
func (s *AIStrategy) refreshShapes() {
	cfg := s.cfg.Shape
	step := s.cfg.AnalysisIntervalMin
	if step < 1 {
		step = 1
	}
	days := cfg.Days
	if days <= 0 {
		days = 45
	}
	smooth := cfg.Smooth
	if smooth <= 0 {
		smooth = 1
	}
	cut := time.Now().AddDate(0, 0, -days)
	today := time.Now()
	rawRoot := filepath.Join(s.cfg.BaseDir(), "raw")
	byTicker := map[string][]dayL{}
	// Ранний отсев по дате из пути (yyyy/mm/dd/тикер.txt), чтобы НЕ декодировать всю
	// многолетнюю историю, а брать только окно профиля — refreshShapes обязан быть быстрым.
	dayFromPath := func(path string) (time.Time, bool) {
		rel, err := filepath.Rel(rawRoot, path)
		if err != nil {
			return time.Time{}, false
		}
		parts := strings.Split(rel, "/")
		if len(parts) < 3 {
			return time.Time{}, false
		}
		var y, mo, d int
		if _, err := fmt.Sscanf(parts[0], "%d", &y); err != nil {
			return time.Time{}, false
		}
		if _, err := fmt.Sscanf(parts[1], "%d", &mo); err != nil {
			return time.Time{}, false
		}
		if _, err := fmt.Sscanf(parts[2], "%d", &d); err != nil {
			return time.Time{}, false
		}
		return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.Local), true
	}
	walk := func(path string) error {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, ".txt") {
			return nil
		}
		fd, ok := dayFromPath(path)
		if !ok || fd.Before(cut) || sameDay(fd, today) {
			return nil // вне окна профиля или незакрытый текущий день
		}
		ticker := strings.TrimSuffix(name, ".txt")
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var bars []BarRecord
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if rec, ok := decodeLine(ticker, line); ok {
				bars = append(bars, rec)
			}
		}
		if len(bars) == 0 {
			return nil
		}
		closes, mins := analysisCloses(bars, step)
		if len(closes) >= 2 {
			byTicker[ticker] = append(byTicker[ticker], dayL{date: fd, dow: fd.Weekday(), closes: closes, mins: mins})
		}
		return nil
	}
	_ = filepath.WalkDir(rawRoot, func(path string, de os.DirEntry, err error) error {
		if de != nil && !de.IsDir() {
			_ = walk(path)
		}
		return nil
	})

	weekMin := cfg.WeekMinDays

	s.shapesLock.Lock()
	s.shapes = map[string]*shapeProfile{}
	for ticker, daysList := range byTicker {
		sort.SliceStable(daysList, func(a, b int) bool { return daysList[a].date.Before(daysList[b].date) })
		if len(daysList) > days {
			daysList = daysList[len(daysList)-days:]
		}
		s.shapes[ticker] = buildShapeProfile(ticker, daysList, step, smooth, weekMin)
	}
	nShapes := len(s.shapes)
	s.shapesLock.Unlock()
	s.log(fmt.Sprintf("[aistrat] профили «типичного» дня пересобраны: тикеров=%d", nShapes))
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

// shape возвращает закешированный профиль тикера (nil, если нет/мало данных).
func (s *AIStrategy) shape(ticker string) *shapeProfile {
	s.shapesLock.RLock()
	sp := s.shapes[ticker]
	s.shapesLock.RUnlock()
	return sp
}

// ---- генерация прогноза по профилю ----

// shapeForecast строит линию прогноза от последнего реального бара до endMin.
// expected path = (μ(tid) − μ(сейчас)) — остаток типичного дня + моментум/EMA-дрейф,
// вокруг — OU-шум с толстыми хвостами и кластерами волатильности.
func (s *AIStrategy) shapeForecast(sp *shapeProfile, day time.Time, todayCloses []float64, todayMins []int, stepMin, startMin, endMin int, ticker string, calib *[24]float64) []fBar {
	if len(todayCloses) == 0 {
		return nil
	}
	cur := todayMins[len(todayMins)-1]
	seed := todayCloses[len(todayCloses)-1]
	if seed <= 0 {
		return nil
	}
	sh := s.cfg.Shape
	mean, _ := sp.meanSigma(day.Weekday())
	curIdx := cur / sp.step
	muCur := sp.meanAt(mean, curIdx)

	// живой моментум последних баров + наклон EMA10/EMA30 (показатели движения бумаги).
	recent := 0.0
	cnt := 0
	for i := len(todayCloses) - 1; i > 0 && (len(todayCloses)-i) <= shapeMomentumN; i-- {
		if todayCloses[i-1] > 0 {
			recent += todayCloses[i]/todayCloses[i-1] - 1
			cnt++
		}
	}
	if cnt > 0 {
		recent /= float64(cnt)
	}
	emaTilt := shapeEMATilt(todayCloses)

	// базовая волатильность шума — реализованная волатильность дня, с полом.
	baseVol := realizedVol(todayCloses)
	if baseVol < 1e-5 {
		baseVol = 1e-5
	}

	// Дневной-константный OU-«рельеф» шума по абсолютным минутам (см. shapeOUDay): текстура
	// прогноза (холмы/доли) НЕ зависит от точки старта cur. Раньше шум сеялся по (тикер, cur),
	// поэтому малейший сдвиг ползунка «at» на один бар ПЕРЕТАСОВЫВАЛ все холмы — прогноз
	// «резко менял структуру». Теперь у каждой минуты своё фиксированное отклонение внутри
	// дня: при построении на разное время/отрезок дня линия меняется плавно (только уровень
	// последней цены и короткий моментум), а рисунок дня стабилен.
	devMap := shapeOUDay(sh, ticker, day, baseVol, stepMin, endMin)
	remaining := float64(endMin - cur)

	out := make([]fBar, 0, (endMin-startMin+stepMin-1)/stepMin+1)
	for t := startMin; t < endMin; t += stepMin {
		idx := t / sp.step
		muT := sp.meanAt(mean, idx)
		relShape := muT - muCur // остаток типичного пути от текущей точки

		decay := 1.0
		if remaining > 0 {
			decay = float64(endMin-t) / remaining
		}
		// текущие показатели движения: моментум и наклон EMA, затухающие к концу дня
		mom := recent * sh.MomentumStrength * decay
		emaD := emaTilt * sh.EMAStrength * decay

		// калиброванный внутридневной дрейф из walk-forward самообучения (см.
		// forecast_wserf.go): накопленное систематическое смещение сети «прогноз vs факт»
		// от текущего часа до t. Знак — как в predictPath (r0 -= calib[h]): bias>0 означает
		// прогноз ВЫШЕ факта (вечерний перекос) → линию опускаем; bias<0 (утренний
		// недокосяк, факт выше прогноза) → линию поднимаем. Так ОСНОВНОЙ shape-график
		// учится на двухлетней реальности и становится точнее (%).
		biasDrift := 0.0
		if calib != nil && sh.BiasStrength != 0 {
			cum := 0.0
			hCur, hT := cur/60, t/60
			if hT >= hCur {
				for h := hCur; h < hT && h < 24; h++ {
					cum += calib[h]
				}
			} else {
				for h := hT; h < hCur && h < 24; h++ {
					cum -= calib[h]
				}
			}
			biasDrift = -cum * sh.BiasStrength // −Σ bias: тянем к фактической тенденции дня
		}

		// OT-отклонение минуты t — фиксированное для (тикер, дата), см. shapeOUDay.
		dev := devMap[t]

		path := relShape + mom + emaD + biasDrift + dev
		path = clampF(path, -shapeMaxLog, shapeMaxLog)
		price := seed * math.Exp(path)
		if price < 0 {
			price = 0
		}
		out = append(out, fBar{min: t, close: math.Round(price*100) / 100})
	}
	return out
}

// shapeOUDay — дневной-константный OU-«рельеф» шума по абсолютным минутам сессии
// (10:00..endMin). Шоки сеются по (тикер, дата) — НЕ по точке старта прогноза, поэтому
// текстура (холмы/доли) одна и та же независимо от того, с какого момента строится
// прогноз («at» на странице). Это устраняет «резкую смену структуры» при движении
// ползунка: сдвиг точки построения меняет только уровень последней цены и короткий
// моментум, а рисунок дня остаётся стабильным. OU с GARCH-кластерами и толстыми
// хвостами (Student-t) накапливаем от открытия сессии, сохраняя реалистичную
// волатильность и «эффект кластеризации» (резкие бары идут сериями).
func shapeOUDay(sh ShapeCfg, ticker string, day time.Time, baseVol float64, stepMin, endMin int) []float64 {
	openMin := 10 * 60 // сессия MOEX открывается в 10:00 МСК
	start := openMin
	if start%stepMin != 0 {
		start = ((start / stepMin) + 1) * stepMin
	}
	// Сед зависит от (тикер, дата): в течение одного дня текстура одна и та же, между
	// разными днями — новая, но тоже детерминированная реализация (номер дня от эпохи).
	dayNum := int(day.Unix() / 86400)
	rng := rand.New(rand.NewSource(shapeSeed(ticker, 0) ^ int64(dayNum)*2654435761))
	dev := make([]float64, endMin)
	varT := baseVol * baseVol
	if varT <= 0 {
		varT = 1e-5
	}
	lastShock := 0.0
	acc := 0.0
	for m := start; m < endMin; m += stepMin {
		varT = sh.GarchLambda*varT + (1-sh.GarchLambda)*lastShock*lastShock
		shock := studentT(rng, sh.TailDF) * math.Sqrt(varT) * sh.VolScale
		shock = clampF(shock, -0.02, 0.02)
		acc = acc*(1-shapeOUMu) + shock // OU-отклонение (стационарная дисперсия ограничена)
		acc = clampF(acc, -shapeMaxLog, shapeMaxLog)
		lastShock = shock
		dev[m] = acc
	}
	return dev
}

// shapeEMATilt возвращает нормированный наклон EMA(быстрая)/EMA(медленная) последних
// баров дня: положительный — бумага восходящая, отрицательный — нисходящая. Кламп ±2%.
func shapeEMATilt(closes []float64) float64 {
	if len(closes) < shapeEmaSlow+1 {
		return 0
	}
	fast, slow := 0.0, 0.0
	fwn := 2.0 / (shapeEmaFast + 1)
	swn := 2.0 / (shapeEmaSlow + 1)
	// EMA с последнего бара назад
	for i := len(closes) - 1; i >= 0; i-- {
		c := closes[i]
		if i == len(closes)-1 {
			fast, slow = c, c
			continue
		}
		fast = c*fwn + fast*(1-fwn)
		slow = c*swn + slow*(1-swn)
		if i == len(closes)-1-60 {
			break // смотрим окно ~60 баров
		}
	}
	if slow <= 0 {
		return 0
	}
	return clampF((fast-slow)/slow, -0.02, 0.02)
}

// shapeSeed — детерминированный сед шума для (тикер, минута) — прогноз стабилен
// между перезагрузками страницы, но выглядит как стохастический рынок.
func shapeSeed(ticker string, cur int) int64 {
	h := int64(2166136261)
	for i := 0; i < len(ticker); i++ {
		h = (h ^ int64(ticker[i])) * 16777619
	}
	return h*31 + int64(cur)*2654435761 + 1000003
}
