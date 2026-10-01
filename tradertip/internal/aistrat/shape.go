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
// тикера по его же истории за последние cfg.Shape.Days торговых дней, отдельно по
// дням недели; профиль уточнён тремя механизмами точности:
//   - веса свежести (RecencyHalflife): свежий режим рынка весит больше старого;
//   - фильтр выбросных дней (OutlierMult): гэповые/отчётные дни не искажают среднее;
//   - аналоговые дни (AnalogK): остаток дня берётся у k исторических дней с похожим
//     недавним ходом (kNN), а не у среднего всех дней — прогноз наследует динамику
//     «таких же» дней.
//
// Прогноз = остаток этого пути от текущей точки (смесь профильного и аналогового) +
// текущий моментум и наклон EMA + калиброванный walk-forward дрейф + шум с толстыми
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
// mean/sigma — по-бакетное взвешенное среднее и разброс лог(цена/открытие) по истории
// (свежие дни весят больше — RecencyHalflife, выбросные дни отфильтрованы); отдельно
// по дням недели (wMean/wSigma), если дней конкретного дня недели достаточно.
// days — дни окна (нужны аналоговому условному профилю, см. analogRemaining).
type shapeProfile struct {
	ticker string
	step   int // минуты на бакет (cfg.AnalysisIntervalMin)
	nb     int // число бакетов = 1440/step
	nDays  int
	days   []dayL
	mean   []float64
	sigma  []float64
	dow    [7]bool // есть ли достаточный профиль конкретного дня недели
	wMean  [7][]float64
	wSigma [7][]float64
	// anaPath — кэш лог-путей дней окна для аналогов (bucketLogPath дорог на каждой
	// точке оценки/прогноза; профиль пересобирается раз в день — кэш живёт столько же).
	anaPath map[*dayL][]float64
}

// dayL — один исторический день тикера (анализ-бары анализа-шага).
type dayL struct {
	date   time.Time
	dow    time.Weekday
	closes []float64
	mins   []int
}

// ---- накопление и финализация по-бакетных статистик ----

// shapAcc — взвешенный накопитель по-бакетных статистик (sum/sumsq — взвешенные суммы,
// w — сумма весов). Веса дают «свежести» (RecencyHalflife); remove — для скользящего
// окна walk-forward оценки (день вышел из окна — статистика откатывается).
type shapAcc struct {
	sum, sumsq, w []float64
}

func newShapAcc(nb int) *shapAcc {
	return &shapAcc{
		sum:   make([]float64, nb),
		sumsq: make([]float64, nb),
		w:     make([]float64, nb),
	}
}

func (a *shapAcc) add(idx int, l, wt float64) {
	if idx < 0 || idx >= len(a.sum) {
		return
	}
	a.sum[idx] += wt * l
	a.sumsq[idx] += wt * l * l
	a.w[idx] += wt
}

// remove — зеркальный вычет (скользящее окно walk-forward: день покинул окно).
func (a *shapAcc) remove(idx int, l, wt float64) {
	a.add(idx, l, -wt)
}

// finalize возвращает сглаженные взвешенные mean/sigma с forward-fill по пустым бакетам
// (до открытия рынка — ноль; после последнего бара — перенос последнего значения).
func (a *shapAcc) finalize(smooth int) (mean, sigma []float64) {
	nb := len(a.w)
	mean = make([]float64, nb)
	sigma = make([]float64, nb)
	lastM, lastS := 0.0, 0.0
	for i := 0; i < nb; i++ {
		if a.w[i] > 0 {
			m := a.sum[i] / a.w[i]
			s := 0.0
			if v := a.sumsq[i]/a.w[i] - m*m; v > 0 {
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

// buildShapeProfile собирает профиль «типичного» дня из списка дней (должен быть
// отсортирован по дате по возрастанию — свежесть считаем от конца). halflife — полураспад
// веса дня (0 — все дни равны); outlierMult — порог выбросных дней по волатильности
// (0 — без фильтра). Свежесть/робастность повышают точность профиля: режим рынка меняется,
// а гэповые/отчётные дни перекашивали средний путь.
func buildShapeProfile(ticker string, days []dayL, step, smooth, weekMin int, halflife, outlierMult float64) *shapeProfile {
	if step < 1 {
		step = 1
	}
	if weekMin < 1 {
		weekMin = 3
	}
	nb := 1440 / step
	kept := filterOutlierDays(days, outlierMult)
	all := newShapAcc(nb)
	var week [7]*shapAcc
	weekCount := [7]int{}
	for i, d := range kept {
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
		wt := dayWeight(i, len(kept), halflife)
		for j, c := range d.closes {
			if c <= 0 {
				continue
			}
			idx := d.mins[j] / step
			l := math.Log(c / open)
			all.add(idx, l, wt)
			week[w].add(idx, l, wt)
		}
	}
	sp := &shapeProfile{ticker: ticker, step: step, nb: nb, nDays: len(kept), days: kept}
	sp.mean, sp.sigma = all.finalize(smooth)
	for w := 0; w < 7; w++ {
		if week[w] != nil && weekCount[w] >= weekMin {
			sp.wMean[w], sp.wSigma[w] = week[w].finalize(smooth)
			sp.dow[w] = true
		}
	}
	return sp
}

// dayWeight — вес дня по «свежести»: экспоненциальное затухание с полураспадом halflife
// торговых дней (последний день окна — вес 1). halflife<=0 — все дни равнозначны.
func dayWeight(pos, n int, halflife float64) float64 {
	if halflife <= 0 || n <= 1 {
		return 1
	}
	age := float64(n - 1 - pos) // 0 у самого свежего дня
	return math.Exp(-age * math.Ln2 / halflife)
}

// filterOutlierDays отбирает «нормальные» дни профиля: день с реализованной волатильностью
// больше outlierMult×медианы окна (гэп, отчётный скачок, сбой записи) исключается целиком —
// он не «типичный» и перекашивает взвешенное среднее. outlierMult<=0 или мало дней — без фильтра.
func filterOutlierDays(days []dayL, outlierMult float64) []dayL {
	if outlierMult <= 0 || len(days) < 8 {
		return days
	}
	rvs := make([]float64, 0, len(days))
	for _, d := range days {
		rvs = append(rvs, dayLogVol(d))
	}
	med := medianF(rvs)
	if med <= 0 {
		return days
	}
	out := make([]dayL, 0, len(days))
	for i, d := range days {
		if rvs[i] <= outlierMult*med {
			out = append(out, d)
		}
	}
	if len(out) < 5 {
		return days // фильтр слишком агрессивен — оставляем как есть
	}
	return out
}

// dayLogVol — реализованная волатильность дня: средняя |лог-доходность| соседних баров.
func dayLogVol(d dayL) float64 {
	if len(d.closes) < 2 {
		return 0
	}
	sum, n := 0.0, 0
	for i := 1; i < len(d.closes); i++ {
		if d.closes[i-1] > 0 {
			sum += math.Abs(math.Log(d.closes[i] / d.closes[i-1]))
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// medianF — медиана (копия слайса, порядок не важен).
func medianF(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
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
		s.shapes[ticker] = buildShapeProfile(ticker, daysList, step, smooth, weekMin, cfg.RecencyHalflife, cfg.OutlierMult)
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
// expected path = остаток дня: смесь (1) безусловного профиля «типичного» дня
// (μ(tid) − μ(сейчас)) и (2) условного аналогового пути — остатков дня у k исторических
// дней, чьё недавнее движение похоже на сегодняшнее (kNN, см. analogRemaining) — плюс
// текущий моментум и наклон EMA, вокруг — OU-шум с толстыми хвостами и кластерами
// волатильности.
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

	// Аналоговый условный профиль (kNN): если истории достаточно, остаток дня берём у
	// исторических дней с похожим недавним ходом — прогноз наследует динамику «таких же»
	// дней, а не среднего по всем (см. analogRemaining).
	var anRel []float64
	if sh.AnalogK > 0 && len(sp.days) >= sh.AnalogK && len(sp.days) >= 6 {
		anRel = analogRemaining(sp, sh, todayCloses, todayMins, cur, baseVol)
	}

	// Дневной-константный OU-«рельеф» шума по абсолютным минутам (см. shapeOUDay): текстура
	// прогноза (холмы/доли) НЕ зависит от точки старта cur. Раньше шум сеялся по (тикер, cur),
	// поэтому малейший сдвиг ползунка «at» на один бар ПЕРЕТАСОВЫВАЛ все холмы — прогноз
	// «резко менял структуру». Теперь у каждой минуты своё фиксированное отклонение внутри
	// дня: при построении на разное время/отрезок дня линия меняется плавно (только уровень
	// последней цены и короткий моментум), а рисунок дня стабилен.
	devMap := shapeOUDay(sh, ticker, day, baseVol, stepMin, endMin)
	// Масштаб текстурного шума (NoiseScale): 0 в конфиге = прежнее поведение (полный шум),
	// значения (0..1] сжимают OU-рельеф — уровни линии ближе к факту (см. shapeOUDay).
	noiseScale := sh.NoiseScale
	if noiseScale <= 0 || noiseScale > 1 {
		noiseScale = 1
	}
	remaining := float64(endMin - cur)

	out := make([]fBar, 0, (endMin-startMin+stepMin-1)/stepMin+1)
	for t := startMin; t < endMin; t += stepMin {
		idx := t / sp.step
		muT := sp.meanAt(mean, idx)
		relShape := muT - muCur // остаток типичного пути от текущей точки
		if anRel != nil {
			// смесь аналогового и профильного остатков (в лог-пространстве от текущей точки)
			relShape = sh.AnalogWeight*anRel[idx] + (1-sh.AnalogWeight)*relShape
		}

		decay := 1.0
		if remaining > 0 {
			decay = float64(endMin-t) / remaining
		}
		// ПРОДОЛЖЕНИЕ текущего хода НА ГЛУБИНУ прогноза: недавний средний ход за бар
		// растягивается на глубину прогноза (aheadBars), а не ставится одноразовым
		// сдвигом уровня. Раньше mom/emaD были сдвигом ~0.03% на ЛЮБОМ горизонте —
		// тренд-продолжение было в десятки раз слабее возможного и на walk-forward
		// метрики не влияло (dir ≈ 0.514 ≈ случай). Затухание decay к закрытию
		// ограничивает экстраполяцию, MomentumStrength/EMAStrength — демпферы.
		aheadBars := float64(t-cur) / float64(stepMin)
		mom := recent * sh.MomentumStrength * decay * aheadBars
		// Наклон EMA: зазор (fast−slow)/slow накоплен примерно за (slow−fast)/2 баров —
		// переводим в оценку хода за бар делением на это число.
		emaSlope := emaTilt / float64(shapeEmaSlow-shapeEmaFast) * 2
		emaD := emaSlope * sh.EMAStrength * decay * aheadBars

		// Калиброванное смещение из walk-forward самообучения (--shape-eval): среднее
		// систематическое отклонение «прогноз vs факт» ПО ГОРИЗОНТУ (часов вперёд от
		// точки старта, shape_calib.json). err = log(прогноз/факт); err>0 — прогноз
		// систематически выше факта на этом горизонте → линию опускаем (−calib).
		// Применяется ПОЛНОЙ силой (не сжимается амплитудой пути) — это измеренная
		// систематика; прежнее применение внутри амплитуды (×0.1) сводило её на нет.
		// Прежнее разложение по абсолютным часам суток смешивало смещения разных
		// горизонтов и на полной силе ухудшало точность — заменено на горизонт.
		biasDrift := 0.0
		if calib != nil && sh.BiasStrength != 0 {
			aheadH := (t - cur) / 60
			if aheadH < 0 {
				aheadH = 0
			} else if aheadH > 23 {
				aheadH = 23
			}
			biasDrift = -calib[aheadH] * sh.BiasStrength
		}

		// OT-отклонение минуты t — фиксированное для (тикер, дата), см. shapeOUDay.
		// Масштаб шума (NoiseScale): текстура не несёт информации о дне — на walk-forward
		// она только увеличивает RMSE и «уводит» уровни линии от факта. Шум сжимается
		// вместе с амплитудой пути (информативная часть и шум сжимаются согласованно).
		dev := devMap[t] * noiseScale

		// Амплитуда ожидаемого пути (Shape.Amplitude / AmpByH): walk-forward оценка
		// точности (--shape-eval) показывает, что полный профильный ход менее точен,
		// чем сжатый (свип 01.10: полный ход = skill −0.04…−0.07, оптимальное сжатие
		// 0.1…0.2 = skill ≈ 0/чуть выше флэта). Амплитуда масштабирует ТОЛЬКО
		// профильный остаток (relShape) — ожидание «типичного дня». Живые показатели
		// СЕГОДНЯШНЕГО движения (моментум, наклон EMA) идут вне амплитуды: это данные
		// текущего дня, их нечестно гасить профильным сжатием. По умолчанию обе силы
		// нулевые (см. config.go): продолжение хода на 5м росс. рынке точности не даёт.
		amp := ampFor(sh, t-cur)
		path := amp*relShape + mom + emaD + biasDrift + dev
		path = clampF(path, -shapeMaxLog, shapeMaxLog)
		price := seed * math.Exp(path)
		if price < 0 {
			price = 0
		}
		out = append(out, fBar{min: t, close: roundSig(price)})
	}
	return out
}

// ampFor — амплитуда пути для горизонта aheadMin: по куска́м горизонта из AmpByH
// ([≤60м, ≤120м, ≤240м, дальше]); пустые/нулевые куски — глобальная Amplitude
// (0 в амплитуде = прежнее поведение, полная амплитуда).
func ampFor(sh ShapeCfg, aheadMin int) float64 {
	if len(sh.AmpByH) > 0 {
		b := 3
		switch {
		case aheadMin <= 60:
			b = 0
		case aheadMin <= 120:
			b = 1
		case aheadMin <= 240:
			b = 2
		}
		if a := sh.AmpByH[b]; a > 0 {
			return a
		}
	}
	amp := sh.Amplitude
	if amp <= 0 {
		amp = 1
	}
	return amp
}

// analogWindowBars — сколько последних баров «сегодня» участвуют в сравнении с утрами
// истории (≈1 час на 5-м анализе): продолжение дня сильнее определяется недавним ходом,
// чем всем путём с открытия.
const analogWindowBars = 12

// analogRemaining — условный (аналоговый) остаток дня по методу k ближайших соседей.
// Сегодняшний недавний ход (последние analogWindowBars баров до cur, в лог-пространстве
// относительно текущей точки) сравнивается с тем же окном каждого исторического дня
// профиля; у k самых похожих (и не выбросных по расстоянию) дней берётся их остаток дня
// от той же точки времени. Возвращается массив длиной nb: ожидаемый лог-сдвиг цены от
// текущего уровня в каждом бакете (analogRemaining[idx]==0 в точке старта). nil — аналоги
// неприменимы (мало истории/нет достаточно похожих дней) — вызывающий остаётся на
// безусловном профиле.
func analogRemaining(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) []float64 {
	curIdx := cur / sp.step
	// сегодняшний лог-путь по бакетам (log(close/open), forward-fill по пропускам)
	todayPath := bucketLogPath(sp, todayCloses, todayMins)
	anchor := curIdx
	if anchor >= sp.nb {
		anchor = sp.nb - 1
	}
	nb := sp.nb
	// порог расстояния: 3×волатильности дня (масштаб случайного расхождения) с полом;
	// дальше — день не «похож», усреднять его хвост вредно.
	maxDist := 3 * baseVol
	if maxDist < 0.004 {
		maxDist = 0.004
	}
	type cand struct {
		rel  []float64 // остаток дня кандидата от его якоря (по бакетам)
		dist float64
	}
	cands := make([]cand, 0, len(sp.days))
	for i := range sp.days {
		d := &sp.days[i]
		if len(d.closes) < 3 {
			continue
		}
		cp, ok := sp.anaPath[d]
		if !ok {
			cp = bucketLogPath(sp, d.closes, d.mins)
			if sp.anaPath == nil {
				sp.anaPath = map[*dayL][]float64{}
			}
			sp.anaPath[d] = cp
		}
		// якорь кандидата — последний бакет с реальным баром ≤ anchor (день мог тормознуть)
		cAnchor := -1
		for i := 0; i < len(d.mins); i++ {
			if b := d.mins[i] / sp.step; b <= anchor {
				cAnchor = b
			}
		}
		if cAnchor < 0 || anchor-cAnchor > analogWindowBars {
			continue // день не дошёл до этой точки (остановка/нет торгов) или сильно отстаёт
		}
		// расстояние: RMS разницы относительных ходов окна (трансляционно инвариантно —
		// сравнивается ФОРМА недавнего движения, а не уровень цены)
		var sq float64
		cN := 0
		for j := 0; j < analogWindowBars; j++ {
			b := anchor - j
			cb := cAnchor - j
			if b < 0 || cb < 0 {
				break
			}
			diff := (todayPath[b] - todayPath[anchor]) - (cp[cb] - cp[cAnchor])
			sq += diff * diff
			cN++
		}
		if cN < analogWindowBars/2 {
			continue // слишком мало совпадающих баров (день с пропусками)
		}
		dist := math.Sqrt(sq / float64(cN))
		if dist > maxDist {
			continue
		}
		// остаток дня кандидата: от его якоря вперёд по бакетам
		rel := make([]float64, nb)
		for i := cAnchor; i < nb; i++ {
			rel[i] = cp[i] - cp[cAnchor]
		}
		cands = append(cands, cand{rel: rel, dist: dist})
	}
	if len(cands) < 2 {
		return nil
	}
	// k ближайших (k ≤ AnalogK, но не больше найденного)
	sort.Slice(cands, func(a, b int) bool { return cands[a].dist < cands[b].dist })
	k := sh.AnalogK
	if k > len(cands) {
		k = len(cands)
	}
	out := make([]float64, nb)
	wSum := 0.0
	for i := 0; i < k; i++ {
		// вес сходства: ближе — весомее (0.004 ≈ характерный масштаб хода бара)
		wt := 1 / (1 + cands[i].dist/0.004)
		wSum += wt
		for idx := 0; idx < nb; idx++ {
			out[idx] += wt * cands[i].rel[idx]
		}
	}
	if wSum <= 0 {
		return nil
	}
	for idx := 0; idx < nb; idx++ {
		out[idx] /= wSum
	}
	return out
}

// bucketLogPath — лог-путь дня по бакетам анализа (log(close/open)) с forward-fill:
// пропущенные бакеты (нет сделок, остановка) наследуют последний известный уровень.
func bucketLogPath(sp *shapeProfile, closes []float64, mins []int) []float64 {
	nb := sp.nb
	out := make([]float64, nb)
	if len(closes) == 0 || len(closes) != len(mins) {
		return out
	}
	open := closes[0]
	if open <= 0 {
		return out
	}
	prev := 0.0
	for i, c := range closes {
		if c <= 0 {
			continue
		}
		b := mins[i] / sp.step
		if b < 0 || b >= nb {
			continue
		}
		out[b] = math.Log(c / open)
		for j := b - 1; j >= 0 && out[j] == 0 && prev != 0; j-- {
			out[j] = prev
		}
		prev = out[b]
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

// roundSig — округление цены до 5 значащих цифр. Для акций дороже 10₽ это те же два
// знака после запятой, а для дешёвых бумаг (FIXR ~0.4₽, NKHP ~0.5₽) округление до
// копейки создавало бы искусственные скачки прогноза до ±1.3% — чистая ошибка квантования.
func roundSig(p float64) float64 {
	if p <= 0 {
		return 0
	}
	m := math.Pow(10, math.Floor(math.Log10(p))-4)
	return math.Round(p/m) * m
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
