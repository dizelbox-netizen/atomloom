package aistrat

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// shape.go — профиль «типичного» внутридневного движения акции (shape prior).
//
// ОСНОВНОЙ прогноз жёлтой линии «ИИ-прогноз» (с 02.10.2026) — многогоризонтный путь
// ПО ВЕКТОРУ ПРИЗНАКОВ (pathvec.go, подход питоновского ансамбля ИИ2): вектор состояния
// → ridge-медианы по горизонтам → путь через узлы + мост Брауна + честный конус.
// Этот файл хранит профиль и служит ФОЛБЭКОМ, когда истории для вектора мало.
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
	// cacheMu защищает ленивые кэши: прогнозы разных горутин (fetch/web) держат
	// forecastMu на ЧТЕНИЕ — одновременная запись в map без мьютекса = гонка.
	cacheMu sync.Mutex
	anaPath map[*dayL][]float64
	// anaFeat — кэш матриц векторов состояния по дням (см. featVecAt/dayFeatVecs):
	// anaFeat[d][b] — вектор состояния дня d в бакете b (nil до прогрева признаков).
	anaFeat map[*dayL][][]float64
	// pv — многогоризонтная модель пути ПО ВЕКТОРУ ПРИЗНАКОВ (pathvec.go, подход
	// ИИ2): узлы прогноза хода дня из ridge-медиан по горизонтам. Заполняется при
	// построении профиля (refreshShapes / walk-forward оценка) если Shape.PathEnabled;
	// nil — фолбэк на профильный/аналоговый путь.
	pv *pathModel
}

// dayL — один исторический день тикера (анализ-бары анализа-шага).
type dayL struct {
	date   time.Time
	dow    time.Weekday
	closes []float64
	mins   []int
	// ctx — междневной контекст дня («сессия назад / неделя назад», см.
	// crossDayCtx): гэп открытия к вчерашнему закрытию, ход вчера, позиция
	// вчерашнего закрытия, недельный дрейф, режим воли — 5 компонент. Считается
	// при сборке профиля по соседям дня в окне и входит в вектор состояния
	// (featVecCtx) — модель пути и kNN-аналоги видят не только «в моменте».
	ctx []float64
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
	// Междневной контекст каждого дня («сессия/неделя назад») — по соседям дня в окне.
	for i := range sp.days {
		sp.days[i].ctx = dayCtxFeat(sp.days, i)
	}
	return sp
}

// dayCtxFeat — междневной контекст дня idx (см. crossDayCtx): окно истории — дни
// ДО idx (по возрастанию даты). Недостаточно истории — нейтральные нули.
func dayCtxFeat(days []dayL, idx int) []float64 {
	if idx <= 0 || idx >= len(days) || len(days[idx].closes) == 0 || days[idx].closes[0] <= 0 {
		return crossDayCtx(0, nil)
	}
	return crossDayCtx(days[idx].closes[0], days[:idx])
}

// todayCtxFeat — междневной контекст ТЕКУЩЕГО дня (вектор состояния live-прогноза):
// история — окно профиля sp.days (текущий день в него не входит), открытие сегодня —
// первый анализ-бар todayCloses.
func todayCtxFeat(sp *shapeProfile, todayCloses []float64) []float64 {
	if sp == nil || len(todayCloses) == 0 || todayCloses[0] <= 0 {
		return crossDayCtx(0, nil)
	}
	return crossDayCtx(todayCloses[0], sp.days)
}

// crossDayCtx — 5 компонент междневного контекста дня по ИСТОРИИ предыдущих сессий
// hist (по возрастанию даты, последняя = вчера) и открытию текущего дня openC
// (≤0 — гэп не определён → 0): 0) гэп открытия к вчерашнему закрытию, 1) ход вчера
// (close/open), 2) положение вчерашнего закрытия в её диапазоне [0..1], 3) недельный
// дрейф открытия к закрытию 5 сессий назад, 4) режим воли (вчера против среднего
// 5 сессий) — компоненты 0/1/3 в единицах дневной воли вчера, кламп ±5 против сбоев.
func crossDayCtx(openC float64, hist []dayL) []float64 {
	z := []float64{0, 0, 0.5, 0, 0}
	n := len(hist)
	if n == 0 {
		return z
	}
	p := &hist[n-1]
	if len(p.closes) < 3 || p.closes[0] <= 0 {
		return z
	}
	volY := realizedVol(p.closes)
	if volY < 1e-4 {
		volY = 1e-4
	}
	po, pc := p.closes[0], p.closes[len(p.closes)-1]
	hi, lo := math.Log(pc/po), math.Log(pc/po)
	for _, c := range p.closes {
		if c <= 0 {
			continue
		}
		if l := math.Log(c / po); l > hi {
			hi = l
		} else if l < lo {
			lo = l
		}
	}
	if openC > 0 && pc > 0 {
		z[0] = clampF(math.Log(openC/pc)/volY, -5, 5)
	}
	z[1] = clampF(math.Log(pc/po)/volY, -5, 5)
	if hi > lo {
		z[2] = (math.Log(pc/po) - lo) / (hi - lo)
	}
	if n >= 5 {
		wk := &hist[n-5]
		if len(wk.closes) > 0 && wk.closes[len(wk.closes)-1] > 0 && openC > 0 {
			z[3] = clampF(math.Log(openC/wk.closes[len(wk.closes)-1])/(volY*math.Sqrt(5)), -5, 5)
		}
		var vsum float64
		for _, d := range hist[n-5:] {
			vsum += realizedVol(d.closes)
		}
		if vm := vsum / 5; vm > 1e-4 {
			z[4] = clampF(math.Log(volY/vm), -3, 3)
		}
	}
	return z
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
	nPath := 0
	for ticker, daysList := range byTicker {
		sort.SliceStable(daysList, func(a, b int) bool { return daysList[a].date.Before(daysList[b].date) })
		if len(daysList) > days {
			daysList = daysList[len(daysList)-days:]
		}
		sp := buildShapeProfile(ticker, daysList, step, smooth, weekMin, cfg.RecencyHalflife, cfg.OutlierMult)
		// Многогоризонтная модель пути по вектору признаков (подход ИИ2) — основной
		// построитель жёлтого прогноза; недообучилась — фолбэк на профиль/аналоги.
		if cfg.PathEnabled {
			if pv := trainPathModel(sp, cfg); pv != nil {
				sp.pv = pv
				nPath++
			}
		}
		s.shapes[ticker] = sp
	}
	nShapes := len(s.shapes)
	s.shapesLock.Unlock()
	s.log(fmt.Sprintf("[aistrat] профили «типичного» дня пересобраны: тикеров=%d, путь по вектору признаков: %d", nShapes, nPath))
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
// ОСНОВНОЙ путь (Shape.PathEnabled, подход питоновских нейросетей ИИ2 — pathvec.go):
// в текущей точке собирается вектор признаков состояния, по каждому горизонту
// {6,12,24,48,96} бакетов модель даёт медианную будущую лог-доходность (узлы),
// путь — кусочно-линейная кривая через узлы + мост Брауна (текстура, нулевая в
// узлах) + калиброванный дрейф; конус lo/hi — квантили OOS-остатков моделей.
// Модель недообучилась (мало истории) — прежний путь: смесь (1) безусловного
// профиля «типичного» дня (μ(tid) − μ(сейчас)) и (2) условного аналогового пути —
// остатков дня у k исторических дней, чьё недавнее движение похоже на сегодняшнее
// (kNN, см. analogRemaining) — плюс текущий моментум и наклон EMA, вокруг — OU-шум
// с толстыми хвостами и кластерами волатильности.
func (s *AIStrategy) shapeForecast(sp *shapeProfile, day time.Time, todayCloses []float64, todayMins []int, stepMin, startMin, endMin int, ticker string, calib *[24]float64) []fBar {
	if len(todayCloses) == 0 {
		return nil
	}
	// Многогоризонтный путь по вектору признаков (pathvec.go) — отражает прогноз хода
	// конкретного дня, а не средний рисунок истории; недоступен — фолбэк ниже.
	if s.cfg.Shape.PathEnabled {
		if pts := s.pathVecForecast(sp, day, todayCloses, todayMins, stepMin, startMin, endMin, ticker, calib); len(pts) > 0 {
			return pts
		}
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
	// дней, а не среднего по всем. Режим агрегации (AnalogMode): "median" — медиана
	// распределения аналогов (робастна к выбросным дням; дефолт) + квантильный конус
	// 10/90% (честный разброс исходов «похожих дней» для полосы вокруг прогноза),
	// "mean" — прежнее взвешенное среднее без конуса.
	var anRel, anLo, anHi []float64
	if sh.AnalogK > 0 && len(sp.days) >= sh.AnalogK && len(sp.days) >= 6 {
		switch strings.ToLower(strings.TrimSpace(sh.AnalogMode)) {
		case "mean":
			anRel = analogRemaining(sp, sh, todayCloses, todayMins, cur, baseVol)
		default:
			anRel, anLo, anHi = analogMedianBand(sp, sh, todayCloses, todayMins, cur, baseVol)
		}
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
		biasDrift := biasDriftAt(calib, sh, cur, t)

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
		fb := fBar{min: t, close: roundSig(price)}
		// Конус аналогов (лог-доходности от якоря) + тот же калиброванный дрейф
		// уровня: полоса показывает ЧЕСТНЫЙ разброс исходов «похожих дней», а не
		// точечную уверенность. Текстурный шум в конус не входит (он не информация).
		if anLo != nil && anHi != nil {
			loP := clampF(anLo[idx]+biasDrift, -shapeMaxLog, shapeMaxLog)
			hiP := clampF(anHi[idx]+biasDrift, -shapeMaxLog, shapeMaxLog)
			fb.lo = roundSig(seed * math.Exp(loP))
			fb.hi = roundSig(seed * math.Exp(hiP))
			if fb.lo > fb.hi {
				fb.lo, fb.hi = fb.hi, fb.lo
			}
		}
		out = append(out, fb)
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

// analogRemaining/analogMedianBand — условный (аналоговый) остаток дня по методу
// k ближайших соседей. Сегодняшний недавний ход (последние analogWindowBars баров
// до cur, в лог-пространстве относительно текущей точки) сравнивается с тем же окном
// каждого исторического дня профиля; у k самых похожих (и не выбросных по расстоянию)
// дней берётся их остаток дня от той же точки времени. Возвращается массив длиной nb:
// ожидаемый лог-сдвиг цены от текущего уровня в каждом бакете (==0 в точке старта).
// nil — аналоги неприменимы (мало истории/нет достаточно похожих дней) — вызывающий
// остаётся на безусловном профиле.
// analogCand — кандидат «похожего дня»: остаток дня от его якоря (по бакетам,
// лог-доходности) и расстояние до сегодняшнего утра.
type analogCand struct {
	rel  []float64
	dist float64
	vol  float64 // реализованная воля дня-кандидата (для нормализации к сегодняшней)
}

// ---- kNN по вектору состояния (подход питоновских ансамблей: признаки → прогноз) ----

const (
	// stateWarmup — прогрев признаков: бакеты раньше него вектора не строим
	// (EMA32/RSI14/воля 32 баров ещё не устоялись).
	stateWarmup = 32
	// stateTimeAdj — окно времени исторического состояния относительно текущего бакета:
	// состояние 12:00 и 13:30 — разные фазы дня (разный остаток дня и режим).
	stateTimeAdj = 24
	// stateMinFwd — минимальный остаток дня у кандидата (короче — нечего усреднять).
	stateMinFwd = 4
	// statePathWin — окно «формы недавнего хода» (баков), добавляемое к вектору:
	// та же трансляционно-инвариантная метрика, что у старого сбора аналогов.
	statePathWin = 12
)

// featWeights — веса компонент вектора при расстоянии (L2). Возвраты/наклоны/RSI —
// основные; режим воли — 0.7 (важен, но не должен доминировать); положение в дне —
// 0.6; время — 0.5 (мягкое притяжение к той же фазе дня); междневной контекст —
// 0.6-0.8 (день/неделя назад кондятся состояние, но не должны вытеснять внутридневную форму).
var featWeights = []float64{
	1, 1, 1, 1, 1, // возвраты r1,r2,r4,r8,r16 (в единицах воли)
	0.7, 0.7, // log(vol8), log(vol8/vol32)
	1, 1, 1, // наклон EMA8, наклон EMA32, спред EMA8-EMA32 (в единицах воли)
	1, // RSI14 (масштаб [-1,1])
	0.6,
	0.5, // время дня (b/nb)
	// междневной контекст (гэп, ход вчера, позиция вчера, недельный дрейф, режим воли):
	0.8, 0.8, 0.6, 0.8, 0.7,
}

// featVecAt — вектор признаков состояния из лог-пути дня lp в бакете b.
// Компоненты (13): возвраты на горизонтах {1,2,4,8,16} баров в единицах воли 8,
// log-воля 8, log-отношение воль 8/32, наклоны EMA8/EMA32 и их спред в единицах
// воли, RSI14 (масштаб [-1,1]), положение в дневном диапазоне [0..1], время b/nb.
// До прогрева (b < stateWarmup) — nil.
func featVecAt(lp []float64, b, nb int) []float64 {
	if b < stateWarmup || b >= nb {
		return nil
	}
	// однобарные диффы и воля
	diffs := make([]float64, 0, 32)
	vol8 := 0.0
	{
		var s8, q8 float64
		n8 := 0
		for k := b - 7; k <= b; k++ {
			d := lp[k] - lp[k-1]
			diffs = append(diffs, d)
			s8 += d
			q8 += d * d
			n8++
		}
		if n8 > 1 {
			v8 := q8/float64(n8) - (s8/float64(n8))*(s8/float64(n8))
			if v8 > 0 {
				vol8 = math.Sqrt(v8)
			}
		}
	}
	if vol8 < 1e-6 {
		vol8 = 1e-6
	}
	vol32 := 0.0
	{
		var s, q float64
		n := 0
		for k := b - 31; k <= b; k++ {
			d := lp[k] - lp[k-1]
			s += d
			q += d * d
			n++
		}
		if n > 1 {
			v := q/float64(n) - (s/float64(n))*(s/float64(n))
			if v > 0 {
				vol32 = math.Sqrt(v)
			}
		}
	}
	if vol32 < 1e-6 {
		vol32 = 1e-6
	}
	// возвраты на горизонтах (z по воле 8)
	rh := func(h int) float64 {
		if b-h < 0 {
			return 0
		}
		return (lp[b] - lp[b-h]) / vol8
	}
	// EMA по лог-пути (считаем до b — вызовется в цикле по всем бакетам дня, стоимость O(nb))
	ema := func(span int) float64 {
		a := 2 / float64(span+1)
		e := lp[0]
		for k := 1; k <= b; k++ {
			e = a*lp[k] + (1-a)*e
		}
		return e
	}
	ema8b, ema32b := ema(8), ema(32)
	ema8p := func() float64 { // ema8 на b-4 (для наклона)
		a := 2 / float64(9)
		e := lp[0]
		for k := 1; k <= b-4; k++ {
			e = a*lp[k] + (1-a)*e
		}
		return e
	}()
	ema32p := func() float64 {
		a := 2 / float64(33)
		e := lp[0]
		for k := 1; k <= b-8; k++ {
			e = a*lp[k] + (1-a)*e
		}
		return e
	}()
	// RSI14 по диффам (усреднениеgain/loss, масштаб [-1,1])
	rsi := 0.0
	{
		var g, l float64
		n := 0
		for k := b - 13; k <= b; k++ {
			if k < 1 {
				continue
			}
			d := lp[k] - lp[k-1]
			if d > 0 {
				g += d
			} else {
				l -= d
			}
			n++
		}
		if n > 0 && g+l > 0 {
			rsi = (g - l) / (g + l)
		}
	}
	// дневной диапазон на текущий момент
	hi, lo := lp[b], lp[b]
	for k := 0; k <= b; k++ {
		if lp[k] > hi {
			hi = lp[k]
		}
		if lp[k] < lo {
			lo = lp[k]
		}
	}
	pos := 0.5
	if hi > lo {
		pos = (lp[b] - lo) / (hi - lo)
	}
	return []float64{
		rh(1), rh(2), rh(4), rh(8), rh(16),
		math.Log(vol8), math.Log(vol8 / vol32),
		(ema8b - ema8p) / vol8, (ema32b - ema32p) / vol8, (ema8b - ema32b) / vol8,
		rsi, pos, float64(b) / float64(nb),
	}
}

// featVecCtx — featVecAt + междневной контекст дня (crossDayCtx, 5 компонент:
// гэп/ход вчера/позиция вчера/недельный дрейф/режим воли). Пустой/битый ctx —
// нейтральные нули, чтобы длины всех векторов совпадали (kNN-дистанция).
func featVecCtx(lp []float64, b, nb int, ctx []float64) []float64 {
	fv := featVecAt(lp, b, nb)
	if fv == nil {
		return nil
	}
	if len(ctx) != 5 {
		ctx = []float64{0, 0, 0.5, 0, 0}
	}
	return append(fv, ctx...)
}

// dayFeatVecs — ленивая матрица векторов состояния дня (по всем бакетам; nil — нет
// вектора). Кэш под cacheMu: прогнозы идут параллельно на чтении forecastMu.
func (sp *shapeProfile) dayFeatVecs(d *dayL) [][]float64 {
	sp.cacheMu.Lock()
	defer sp.cacheMu.Unlock()
	if sp.anaFeat == nil {
		sp.anaFeat = map[*dayL][][]float64{}
	}
	if m, ok := sp.anaFeat[d]; ok {
		return m
	}
	// dayLogPath берёт тот же мьютекс (не реентерабельный) — считаем путь инлайн.
	if lp, ok := sp.anaPath[d]; ok {
		m := make([][]float64, sp.nb)
		for b := stateWarmup; b < sp.nb; b++ {
			m[b] = featVecCtx(lp, b, sp.nb, d.ctx)
		}
		sp.anaFeat[d] = m
		return m
	}
	lp := bucketLogPath(sp, d.closes, d.mins)
	if sp.anaPath == nil {
		sp.anaPath = map[*dayL][]float64{}
	}
	sp.anaPath[d] = lp
	m := make([][]float64, sp.nb)
	for b := stateWarmup; b < sp.nb; b++ {
		m[b] = featVecCtx(lp, b, sp.nb, d.ctx)
	}
	sp.anaFeat[d] = m
	return m
}

// dayLogPath — ленивый кэш лог-пути дня (аналогичен anaPath, под тем же мьютексом).
func (sp *shapeProfile) dayLogPath(d *dayL) []float64 {
	sp.cacheMu.Lock()
	defer sp.cacheMu.Unlock()
	if sp.anaPath == nil {
		sp.anaPath = map[*dayL][]float64{}
	}
	if lp, ok := sp.anaPath[d]; ok {
		return lp
	}
	lp := bucketLogPath(sp, d.closes, d.mins)
	sp.anaPath[d] = lp
	return lp
}

// analogStateCollect — сбор кандидатов kNN по ВЕКТОРУ СОСТОЯНИЯ (подход питоновских
// ансамблей: признаки → прогноз). У сегодняшнего состояния (последний анализ-бар)
// собирается вектор признаков; ищутся k ближайших состояний ИСТОРИИ (все дни окна ×
// бакеты в окне ±stateTimeAdj, с достаточным прогревом и остатком дня); расстояние —
// взвешенное L2 векторов + шейп недавнего окна хода (z по воле дня). У найденных
// состояний берётся их остаток дня (лог-доходности от якоря) — та же структура
// analogCand, что у старого сбора, поэтому агрегаторы (медиана+конус/среднее)
// работают без изменений. nil — кандидатов меньше двух.
func analogStateCollect(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) []analogCand {
	if len(todayCloses) < stateWarmup+2 {
		return nil
	}
	todayPath := bucketLogPath(sp, todayCloses, todayMins)
	anchor := cur / sp.step
	if anchor >= sp.nb {
		anchor = sp.nb - 1
	}
	// Вектор «сегодня» — с тем же междневным контекстом, что у дней истории
	// (dayFeatVecs): гэп/ход вчера/позиция вчера/недельный дрейф/режим воли по
	// окну профиля, открытие сегодня — первый анализ-бар.
	tv := featVecCtx(todayPath, anchor, sp.nb, todayCtxFeat(sp, todayCloses))
	if tv == nil {
		return nil
	}
	loB := anchor - stateTimeAdj
	if loB < stateWarmup {
		loB = stateWarmup
	}
	hiB := anchor + stateTimeAdj
	if hiB > sp.nb-stateMinFwd {
		hiB = sp.nb - stateMinFwd
	}
	if hiB < loB {
		return nil
	}
	// масштаб шейп-члена: z по воле дня (с полом), как maxDist старого сбора
	zvol := baseVol
	if zvol < 0.001 {
		zvol = 0.001
	}
	pathWin := func(path []float64, cb int) float64 {
		var sq float64
		n := 0
		for j := 0; j < statePathWin; j++ {
			b := anchor - j
			cb2 := cb - j
			if b < 0 || cb2 < 0 {
				break
			}
			diff := (todayPath[b] - todayPath[anchor]) - (path[cb2] - path[cb])
			sq += diff * diff
			n++
		}
		if n == 0 {
			return 0
		}
		return math.Sqrt(sq/float64(n)) / zvol
	}
	cands := make([]analogCand, 0, 256)
	for i := range sp.days {
		d := &sp.days[i]
		if len(d.closes) < stateWarmup/2 {
			continue
		}
		path := sp.dayLogPath(d)
		feats := sp.dayFeatVecs(d)
		dVol := realizedVol(d.closes) // воля дня-кандидата — одна на все его якоря cb
		for cb := loB; cb <= hiB; cb++ {
			hv := feats[cb]
			if hv == nil {
				continue
			}
			dist := 0.0
			for k := range tv {
				x := (tv[k] - hv[k]) * featWeights[k]
				dist += x * x
			}
			dist = math.Sqrt(dist) + pathWin(path, cb)
			rel := make([]float64, sp.nb)
			for i2 := cb; i2 < sp.nb; i2++ {
				rel[i2] = path[i2] - path[cb]
			}
			cands = append(cands, analogCand{rel: rel, dist: dist, vol: dVol})
		}
	}
	if len(cands) < 2 {
		return nil
	}
	sort.Slice(cands, func(a, b int) bool { return cands[a].dist < cands[b].dist })
	if sh.AnalogK < len(cands) {
		cands = cands[:sh.AnalogK]
	}
	return cands
}

// analogCandsOf — выбор сборщика кандидатов: AnalogState — новый kNN по вектору
// состояния (признаки → прогноз, как у питоновских ансамблей), иначе прежний сбор
// по форме утреннего окна. Новый сбор молчит (мало истории/вектора) — откат на старый.
// После сбора — вол-нормализация (AnalogVolNorm): кандидаты отобраны по ФОРМЕ хода, но их
// остатки несут волю СВОЕГО дня: у спокойного сегодняшнего дня аналог «шумного» дня даёт
// вдвое завышенные пики/низы прогноза (жалоба «не реальные диапазоны»). Остаток пути
// кандидата масштабируется к сегодняшней реализованной воле (baseVol/candVol, кламп
// [0.5..2] — от вырожденных воль); медленное PathSwing дальше калибрует остаточную
// разницу размахов уже в единицах сегодняшнего режима.
func analogCandsOf(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) []analogCand {
	var cands []analogCand
	if sh.AnalogState {
		if c := analogStateCollect(sp, sh, todayCloses, todayMins, cur, baseVol); c != nil {
			cands = c
		}
	}
	if cands == nil {
		cands = analogCollect(sp, sh, todayCloses, todayMins, cur, baseVol)
	}
	if sh.AnalogVolNorm && baseVol > 1e-5 {
		for i := range cands {
			cv := cands[i].vol
			if cv < 1e-5 {
				cv = 1e-5
			}
			k := baseVol / cv
			if k < 0.5 {
				k = 0.5
			} else if k > 2 {
				k = 2
			}
			if k == 1 {
				continue
			}
			for j := range cands[i].rel {
				cands[i].rel[j] *= k
			}
		}
	}
	return cands
}

// analogCollect — сбор кандидатов kNN «похожих дней»: дни с похожим недавним ходом
// (RMS разницы относительных путей окна, трансляционно инвариантно), отсортированные
// по расстоянию. Общая для агрегаторов analogRemaining/analogMedianBand.
func analogCollect(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) []analogCand {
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
	cands := make([]analogCand, 0, len(sp.days))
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
		cands = append(cands, analogCand{rel: rel, dist: dist, vol: realizedVol(d.closes)})
	}
	if len(cands) < 2 {
		return nil
	}
	// k ближайших (k ≤ AnalogK, но не больше найденного)
	sort.Slice(cands, func(a, b int) bool { return cands[a].dist < cands[b].dist })
	if sh.AnalogK < len(cands) {
		cands = cands[:sh.AnalogK]
	}
	return cands
}

// analogRemaining — взвешенное СРЕДНЕЕ остатков аналоговых дней (режим analog_mode
// "mean", прежнее поведение): ближе — весомее (вес 1/(1+dist/0.004)).
func analogRemaining(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) []float64 {
	cands := analogCandsOf(sp, sh, todayCloses, todayMins, cur, baseVol)
	if len(cands) < 2 {
		return nil
	}
	nb := sp.nb
	out := make([]float64, nb)
	wSum := 0.0
	for _, c := range cands {
		// вес сходства: ближе — весомее (0.004 ≈ характерный масштаб хода бара)
		wt := 1 / (1 + c.dist/0.004)
		wSum += wt
		for idx := 0; idx < nb; idx++ {
			out[idx] += wt * c.rel[idx]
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

// analogMedianBand — агрегация аналогов через МЕДИАНУ распределения «похожих дней»
// (режим analog_mode "median", новый дефолт): медиана робастна к выбросным дням,
// которые у среднего тянут линию фантомно. Попутно возвращает квантильный конус
// 15/85% распределения аналогов по каждому бакету — ЧЕСТНЫЙ разброс исходов
// «похожих дней» (для полосы вокруг прогноза вместо текстурного OU-шума).
// Возвращает (медиана, lo, hi); nil — аналоги неприменимы.
func analogMedianBand(sp *shapeProfile, sh ShapeCfg, todayCloses []float64, todayMins []int, cur int, baseVol float64) ([]float64, []float64, []float64) {
	cands := analogCandsOf(sp, sh, todayCloses, todayMins, cur, baseVol)
	if len(cands) < 2 {
		return nil, nil, nil
	}
	return analogAggregate(cands, sp.nb)
}

// analogAggregate — медиана + квантильный конус 10/90% распределения кандидатов
// по каждому бакету (общая для профильного пути и пути по вектору признаков).
func analogAggregate(cands []analogCand, nb int) ([]float64, []float64, []float64) {
	if len(cands) < 2 {
		return nil, nil, nil
	}
	col := make([]float64, len(cands))
	med := make([]float64, nb)
	lo := make([]float64, nb)
	hi := make([]float64, nb)
	for idx := 0; idx < nb; idx++ {
		for ci := range cands {
			col[ci] = cands[ci].rel[idx]
		}
		sort.Float64s(col)
		med[idx] = medianF(col)
		lo[idx] = quantileF(col, 0.10)
		hi[idx] = quantileF(col, 0.90)
	}
	return med, lo, hi
}

// analogSwing — типичный размах хода «похожего дня»: МЕДИАНА размахов (max−min)
// остатков отдельных аналогов на отрезке от якоря до конца дня. Медиана путей
// (analogAggregate) сжимает ход — усреднение гасит индивидуальные размахи; размах
// же РЕАЛЬНОГО дня соответствует размаху одного случайного дня из распределения.
// Используется калибровкой размаха пути по вектору (PathSwing, pathvec.go).
func analogSwing(cands []analogCand, fromB, nb int) float64 {
	if len(cands) == 0 {
		return 0
	}
	spans := make([]float64, 0, len(cands))
	for _, c := range cands {
		mx, mn := c.rel[fromB], c.rel[fromB]
		for idx := fromB; idx < nb; idx++ {
			if c.rel[idx] > mx {
				mx = c.rel[idx]
			}
			if c.rel[idx] < mn {
				mn = c.rel[idx]
			}
		}
		spans = append(spans, mx-mn)
	}
	return medianF(spans)
}

// quantileF — эмпирический квантиль q∈[0,1] отсортированного массива (линейная интерполяция).
func quantileF(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := q * float64(n-1)
	i := int(pos)
	if i >= n-1 {
		return sorted[n-1]
	}
	frac := pos - float64(i)
	return sorted[i]*(1-frac) + sorted[i+1]*frac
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
