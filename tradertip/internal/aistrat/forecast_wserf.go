package aistrat

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// forecast_wserf.go — walk-forward механизм САМООБУЧЕНИЯ нейросети прогноза графика
// (forecast_net) по всей накопленной истории raw.
//
// Идея (что просилось): «построить прогноз за вчерашний день, сравнить с реальным
// графиком, провести самоанализ и самообучение — и так перебрать все дни за последние
// 2 года по всем акциям». Реализация:
//
//	1. Все дни всех тикеров выстраиваются хронологически (walk-forward, без утечки
//	   будущего — модель на каждом шаге обучена ТОЛЬКО на прошлой истории).
//	2. Первые warmupDays календарных дней формируют стартовую модель.
//	3. Далее каждый новый день ПРОГНОЗИРУЕТСЯ текущей моделью и сравнивается с реальным
//	   графиком дня — самоанализ: накапливаются MSE/random-walk MSE/directional accuracy,
//	   а также систематическое смещение (средняя ошибка прогноз−факт) по каждому
//	   (тикер, час суток).
//	4. Каждые blockDays календарных дней сеть ПЕРЕОБУЧАЕТСЯ (self-learning) на скользящем
//	   окне retrainWindow календарных дней: впитывает только что прошедшие дни и становится
//	   точнее на будущее.
//	5. В конце модель переобучается на ВСЕЙ истории и атомарно сохраняется вместе
//	   с калибровкой смещения в forecast-store (и подгружается в память, чтобы
//	   живой прогноз сразу вычитал выученное систематическое смещение). Печатается отчёт
//	   о том, как точность OOS менялась по блокам времени.

const (
	// calibMinN is a minimum aggregation count, not a statistical-significance
	// threshold. Forecast points can be strongly dependent within a day.
	calibMinN = 5

	// calibShrinkN — сила усадки пер-тикерного отклонения к глобальному часовому
	// смещению (shape-eval): при n наблюдениях отклонение учится с весом n/(n+N) —
	// до набора статистики тикер почти не отклоняется от рынка (сырая оценка шумит).
	calibShrinkN = 20
)

// wfDay — один исторический день тикера для walk-forward (анализ-бары).
type wfDay struct {
	ticker string
	date   time.Time
	closes []float64
	mins   []int
}

const (
	calibrationBasisNetwork = "raw_one_step_simple_return_error_v1"
	calibrationBasisShape   = "raw_shape_log_error_by_horizon_v1"
)

// fCalibStore contains per-ticker corrections. Basis declares the target units
// and grouping; empty legacy basis and complete input provenance remain unknown.
// A target definition alone never establishes economic or execution authority.
type fCalibStore struct {
	Fit        *ShapeCalibrationFit   `json:"fit,omitempty"`
	NetworkFit *NetworkCalibrationFit `json:"networkFit,omitempty"`
	Basis      string                 `json:"basis,omitempty"` // empty means legacy/unknown target definition
	Step       int                    `json:"step"`            // бар анализа, мин
	Per        map[string][24]float64 `json:"per"`             // по тикерам: [час суток]среднее смещение
}

// ForecastWalkReport — результат walk-forward самообучения: метрики по блокам времени,
// итоги по всему OOS-периоду и пути сохранённых артефактов.
type ForecastWalkReport struct {
	Tickers    int       `json:"tickers"`
	EvalDays   int       `json:"eval_days"`
	EvalSeries int       `json:"eval_series"` // ticker/contiguous segments, not independent dates
	Examples   int       `json:"examples"`
	FirstDate  string    `json:"first_date"`
	LastDate   string    `json:"last_date"`
	Blocks     []FwBlock `json:"blocks"`
	BlockCount int       `json:"block_count"`
	// Итоги по всему отложенному (OOS) периоду.
	TotalMse   float64 `json:"total_mse"`
	TotalRwMse float64 `json:"total_rw_mse"`
	TotalDir   float64 `json:"total_dir_acc"`
	// Самообученная калибровка смещения (сколько тикеров получили ненулевой профиль).
	CalibTicked int    `json:"calib_tickers"`
	SavedModel  string `json:"saved_model"`
	SavedCalib  string `json:"saved_calib"`
}

// FwBlock — метрики одного блока времени (между переобучениями) на отложенных днях.
type FwBlock struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	Days     int     `json:"days"`
	Series   int     `json:"series"`
	Examples int     `json:"examples"`
	Mse      float64 `json:"mse"`
	RwMse    float64 `json:"rw_mse"`
	DirAcc   float64 `json:"dir_acc"`
	RmsePct  float64 `json:"rmse_pct"` // корень из MSE в % (масштаб ошибки прогноза бара)
}

// ---- чтение истории из raw ----

// collectForecastDays собирает дни всех тикеров raw за последние days календарных дней
// (текущий незакрытый день исключается). Уже на уровне пути (yyyy/mm/dd/тикер.txt)
// отсеиваются файлы вне окна — чтобы не декодировать многолетнюю историю целиком.
func collectForecastDays(rawRoot string, step, days int, today time.Time) ([]wfDay, error) {
	if days <= 0 {
		days = 730
	}
	return readForecastDays(rawRoot, step, forecastDate(today).AddDate(0, 0, -days), today)
}

// wfAcc — накопитель метрик одного блока (и глобальных): одношаговые ошибки + смещение
// по (тикер, час) в k-ойт связи.
type wfAcc struct {
	mse, rw, dir float64
	n            int
	calSum       map[string]*[24]float64
	calCnt       map[string]*[24]int
	trace        *networkCalibrationTrace
}

func newWfAcc() *wfAcc {
	return &wfAcc{calSum: map[string]*[24]float64{}, calCnt: map[string]*[24]int{}}
}

// evalDayFnet прогоняет модель по дню (OOS): для каждого бара предсказывается доходность
// следующего шага и сравнивается с реальной (самоанализ «прогноз vs реальный график»).
func evalDayFnet(m *fnet, d wfDay, acc *wfAcc) {
	_ = evalDayFnetContext(context.Background(), m, d, acc)
}

func evalDayFnetContext(ctx context.Context, m *fnet, d wfDay, acc *wfAcc) error {
	if acc.trace != nil && acc.trace.err != nil {
		return acc.trace.err
	}
	for i := fnetK; i < len(d.closes)-1; i++ {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		x := fnetFeaturesAt(d.closes, d.mins, i)
		p := m.predictReturn(&x)
		y := 0.0
		if d.closes[i] > 0 {
			y = clipReturn(d.closes[i+1]/d.closes[i] - 1)
		}
		diff := p - y
		if acc.trace != nil {
			acc.trace.observe(d, i, acc.trace.step, p, y, diff)
			if acc.trace.err != nil {
				return acc.trace.err
			}
		}
		acc.mse += diff * diff
		acc.rw += y * y // MSE тривиального baseline «random walk» (прогноз 0 изменения)
		if (p >= 0 && y >= 0) || (p < 0 && y < 0) {
			acc.dir++
		}
		acc.n++
		h := d.mins[i] / 60
		if h < 0 {
			h = 0
		} else if h > 23 {
			h = 23
		}
		if acc.calSum[d.ticker] == nil {
			acc.calSum[d.ticker] = &[24]float64{}
			acc.calCnt[d.ticker] = &[24]int{}
		}
		acc.calSum[d.ticker][h] += diff
		acc.calCnt[d.ticker][h]++
	}
	return workCheck(ctx)
}

// WalkForwardForecast — самообучение нейросети прогноза графика по всей накопленной
// истории raw в хронологическом порядке (walk-forward, без утечки будущего). См. шапку
// файла. Параметры:
//   - rawDir       — каталог с сырыми файлами дней (<год>/<мес>/<день>/<тикер>.txt);
//   - days         — сколько календарных дней истории охватить (по умолч. 730 ≈ 2 года);
//   - warmupDays   — сколько календарных дней с начала формируют стартовую модель;
//   - retrainWindow— скользящее окно (календарных дней) обучающего буфера при переобучении;
//   - blockDays    — частота переобучения: каждые N календарных дней (≤0 → 14).
func (s *AIStrategy) WalkForwardForecast(rawDir string, days, warmupDays, retrainWindow, blockDays int) (*ForecastWalkReport, error) {
	return s.WalkForwardForecastContext(context.Background(), rawDir, days, warmupDays, retrainWindow, blockDays)
}

// The complete deterministic research computation has no store, broker or
// publication side effects and uses an explicit source root and clock.
func (s *AIStrategy) networkCalibrationCandidateContext(ctx context.Context, rawDir string, days, warmupDays, retrainWindow, blockDays int, asOf time.Time) (*ForecastWalkReport, *fnet, *fCalibStore, error) {
	return s.networkCalibrationCandidateForAlgorithm(ctx, rawDir, days, warmupDays, retrainWindow, blockDays, asOf, forecastAlgorithmHash())
}

func (s *AIStrategy) networkCalibrationCandidateForAlgorithm(ctx context.Context, rawDir string, days, warmupDays, retrainWindow, blockDays int, asOf time.Time, algorithm string) (*ForecastWalkReport, *fnet, *fCalibStore, error) {
	if err := workCheck(ctx); err != nil {
		return nil, nil, nil, err
	}
	legacyOutput := algorithm == legacyForecastAlgorithmHash()
	if !knownForecastAlgorithm(algorithm) {
		return nil, nil, nil, fmt.Errorf("unknown forecast training algorithm")
	}

	if days <= 0 {
		days = 730
	}
	if warmupDays <= 0 {
		warmupDays = 120
	}
	if blockDays <= 0 {
		blockDays = 14
	}
	if retrainWindow < warmupDays {
		retrainWindow = warmupDays
	}
	if days > 1000000 || warmupDays > 1000000 || blockDays > 1000000 || retrainWindow > 1000000 {
		return nil, nil, nil, fmt.Errorf("network calibration calendar budget exceeded")
	}
	daysList, inputs, err := readForecastInputsContext(ctx, rawDir, s.cfg.AnalysisIntervalMin, forecastDate(asOf).AddDate(0, 0, -days), asOf)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(daysList) == 0 {
		return nil, nil, nil, fmt.Errorf("нет данных для walk-forward в %s", rawDir)
	}
	sort.SliceStable(daysList, func(a, b int) bool { return daysList[a].date.Before(daysList[b].date) })

	logf := func(f string, a ...interface{}) {
		if s.log != nil {
			s.log(fmt.Sprintf(f, a...))
		}
	}

	// Стартовая модель на первых warmupDays днях (мин. 30 серий, иначе добираем вперёд).
	trainModel := func(days []wfDay) (*fnet, error) {
		series := make([]fSeries, 0, len(days))
		for _, d := range days {
			if err := workCheck(ctx); err != nil {
				return nil, err
			}
			series = append(series, fSeries{closes: d.closes, mins: d.mins, date: d.date})
		}
		model := initializeFnet(legacyOutput)
		if err := model.trainWithAlgorithm(ctx, series, s.log, algorithm); err != nil {
			return nil, err
		}
		return model, nil
	}
	warmup, rest := splitForecastWarmup(daysList, warmupDays, 30)
	if len(rest) == 0 {
		return nil, nil, nil, fmt.Errorf("нет отложенных оценок: сеть и калибровка не изменены")
	}
	train := append([]wfDay{}, daysList[:len(warmup)]...)
	trace := newNetworkCalibrationTrace(days, warmupDays, retrainWindow, blockDays, algorithm)

	m, err := trainModel(train)
	if err != nil {
		return nil, nil, nil, err
	}
	logf("[forecast-wself] стартовая модель: серий=%d (raw=%s, окно=+%dd от %s)",
		len(train), rawDir, warmupDays, daysList[0].date.Format("2006-01-02"))

	rep := &ForecastWalkReport{
		Tickers:   uniqueTickerCount(daysList),
		FirstDate: daysList[0].date.Format("2006-01-02"),
		LastDate:  daysList[len(daysList)-1].date.Format("2006-01-02"),
	}

	// Группируем остаток в блоки по blockDays (календарной границе дня блока).
	type block struct {
		days []wfDay
		end  time.Time
	}
	var blocks []block
	curEnd := time.Time{}
	for _, d := range rest {
		if curEnd.IsZero() || !d.date.Before(curEnd) {
			curEnd = d.date.AddDate(0, 0, blockDays)
			blocks = append(blocks, block{end: curEnd})
		}
		blocks[len(blocks)-1].days = append(blocks[len(blocks)-1].days, d)
	}

	gcalSum := map[string]*[24]float64{}
	gcalCnt := map[string]*[24]int{}
	mergeCalib := func(acc *wfAcc) {
		for tk, s := range acc.calSum {
			if gcalSum[tk] == nil {
				gcalSum[tk] = &[24]float64{}
				gcalCnt[tk] = &[24]int{}
			}
			for h := 0; h < 24; h++ {
				gcalSum[tk][h] += s[h]
				gcalCnt[tk][h] += acc.calCnt[tk][h]
			}
		}
	}

	var totMse, totRw, totDir float64
	for bi, bl := range blocks {
		if err := workCheck(ctx); err != nil {
			return nil, nil, nil, err
		}
		acc := newWfAcc()
		acc.trace = trace
		if err := trace.begin(m, train, bl.days, s.cfg.AnalysisIntervalMin); err != nil {
			return nil, nil, nil, err
		}
		for _, d := range bl.days {
			if err := evalDayFnetContext(ctx, m, d, acc); err != nil {
				return nil, nil, nil, err
			}
		}
		if err := trace.end(acc); err != nil {
			return nil, nil, nil, err
		}
		mse, rw, dir := 0.0, 0.0, 0.0
		if acc.n > 0 {
			mse, rw, dir = acc.mse/float64(acc.n), acc.rw/float64(acc.n), acc.dir/float64(acc.n)
		}
		rep.Blocks = append(rep.Blocks, FwBlock{
			From:     bl.days[0].date.Format("2006-01-02"),
			To:       bl.days[len(bl.days)-1].date.Format("2006-01-02"),
			Days:     uniqueForecastDates(bl.days),
			Series:   len(bl.days),
			Examples: acc.n,
			Mse:      mse, RwMse: rw, DirAcc: dir, RmsePct: math.Sqrt(mse) * 100,
		})
		totMse += acc.mse
		totRw += acc.rw
		totDir += acc.dir
		rep.Examples += acc.n
		rep.EvalDays += uniqueForecastDates(bl.days)
		rep.EvalSeries += len(bl.days)
		mergeCalib(acc)
		logf("[forecast-wself] блок %d/%d (%s..%s): дней=%d примеров=%d val MSE=%.7f rw=%.7f dir=%.3f",
			bi+1, len(blocks), bl.days[0].date.Format("2006-01-02"), bl.days[len(bl.days)-1].date.Format("2006-01-02"),
			uniqueForecastDates(bl.days), acc.n, mse, rw, dir)

		// САМООБУЧЕНИЕ: впитываем блок и переобучаем на скользящем окне.
		blockCut := bl.days[len(bl.days)-1].date.AddDate(0, 0, -retrainWindow)
		for _, d := range bl.days {
			train = append(train, d)
		}
		kept := make([]wfDay, 0, len(train))
		for _, f := range train {
			if !f.date.Before(blockCut) {
				kept = append(kept, f)
			}
		}
		train = kept
		m, err = trainModel(train)
		if err != nil {
			return nil, nil, nil, err
		}
		logf("[forecast-wself]   день блока впитан: окно обучения=%d серий → сеть переобучена", len(train))
	}

	rep.BlockCount = len(blocks)
	if rep.Examples > 0 {
		rep.TotalMse = totMse / float64(rep.Examples)
		rep.TotalRwMse = totRw / float64(rep.Examples)
		rep.TotalDir = totDir / float64(rep.Examples)
	}

	// Финальное переобучение на ВСЕЙ истории (для живой модели) и сохранение.
	finM, err := trainModel(daysList)
	if err != nil {
		return nil, nil, nil, err
	}
	// The final refit is a different model from every preceding OOS block.
	// Its receipt describes training, never those older models' validation.
	fit, err := captureForecastFit(finM, "walk_forward_final_refit", algorithm, inputs, daysList, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	finM.Fit = fit

	// Калибровка смещения: средняя ошибка (прогноз−факт) по (тикер, час).
	store := &fCalibStore{Basis: calibrationBasisNetwork, Step: s.cfg.AnalysisIntervalMin, Per: map[string][24]float64{}}
	calibTicked := 0
	for tk := range gcalSum {
		var per [24]float64
		any := false
		for h := 0; h < 24; h++ {
			if gcalCnt[tk][h] >= calibMinN {
				per[h] = gcalSum[tk][h] / float64(gcalCnt[tk][h])
				if per[h] != 0 {
					any = true
				}
			}
		}
		store.Per[tk] = per
		if any {
			calibTicked++
		}
	}
	if err := trace.finish(finM, store); err != nil {
		return nil, nil, nil, err
	}
	rep.CalibTicked = calibTicked
	if err := workCheck(ctx); err != nil {
		return nil, nil, nil, err
	}
	return rep, finM, store, nil
}

// uniqueTickerCount возвращает число уникальных тикеров в списке дней.
func uniqueTickerCount(days []wfDay) int {
	seen := map[string]bool{}
	for _, d := range days {
		seen[d.ticker] = true
	}
	return len(seen)
}

func uniqueForecastDates(days []wfDay) int {
	seen := map[time.Time]bool{}
	for _, day := range days {
		seen[forecastDate(day.date)] = true
	}
	return len(seen)
}

// ---- хранение/доступ к калибровке ----

// calibPath — путь к файлу калибровки смещения прогноза.
func (s *AIStrategy) calibPath() string {
	dir, err := s.cfg.Dir("models")
	if err != nil {
		return filepath.Join(s.cfg.BaseDir(), "forecast_calib.json")
	}
	return filepath.Join(dir, "forecast_calib.json")
}

// saveCalib replaces network calibration through the same complete-set transaction.
func (s *AIStrategy) saveCalib(c *fCalibStore) error {
	update, err := s.beginForecastUpdate()
	if err != nil {
		return err
	}
	defer update.close()
	_, err = update.commit(update.base.network, c, update.base.shapeCalibration)
	return err
}

// loadCalib reads the entire set; no independently loaded family can mix versions.
// ВНИМАНИЕ: вызывается только из Open(), который уже держит s.mu (запись), поэтому
// блокировку ЗДЕСЬ НЕ БЕРЁМ — иначе самоблокировка (RWMutex не реентерабелен).
func (s *AIStrategy) loadCalib() error {
	return s.loadForecastSnapshot()
}

// calibFor возвращает профиль смещения по часам для тикера (nil, если нет/мало данных).
// Значение-копия: указатель безопасен после выхода из блокировки.
func (s *AIStrategy) calibFor(ticker string) *[24]float64 {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	return s.calibRead(ticker)
}

// calibRead возвращает профиль смещения тикера БЕЗ взятия блокировки — вызывается только
// тогда, когда вызывающий уже держит s.mu (RLock), напр. в Forecast всю дорогу держится
// RLock, и повторное RLock при ожидающем writer'е привело бы к взаимоблокировке.
func (s *AIStrategy) calibRead(ticker string) *[24]float64 {
	c := s.fCalib
	if c == nil {
		return nil
	}
	if p, ok := c.Per[ticker]; ok {
		return &p
	}
	return nil
}

// Summary возвращает краткую сводку отчёта для консоли.
func (r *ForecastWalkReport) Summary() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Walk-forward самообучение прогноза графика: тикеров=%d дней(OOS)=%d (%s..%s)\n",
		r.Tickers, r.EvalDays, r.FirstDate, r.LastDate))
	sb.WriteString("  Итог по всем отложенным дням (без утечки будущего):\n")
	sb.WriteString(fmt.Sprintf("    val MSE=%.7f | random-walk MSE=%.7f | directional=%.3f (случай 0.50)\n",
		r.TotalMse, r.TotalRwMse, r.TotalDir))
	beat := "да, сеть бьёт random walk"
	if r.TotalMse >= r.TotalRwMse {
		beat = "нет, сеть ≈ random walk (одношаг — почти случайный; реализм даёт shape-профиль)"
	}
	sb.WriteString("    сеть бьёт random walk: " + beat + "\n")
	sb.WriteString("  Эволюция точности по блокам (самообучение):\n")
	for i, b := range r.Blocks {
		trend := ""
		if i > 0 {
			if b.Mse < r.Blocks[i-1].Mse {
				trend = "↓ лучше"
			} else if b.Mse > r.Blocks[i-1].Mse {
				trend = "↑ хуже"
			} else {
				trend = "="
			}
		}
		sb.WriteString(fmt.Sprintf("    %s..%s  дней=%d  MSE=%.7f  rw=%.7f  rmse=%.2f%%  dir=%.3f  %s\n",
			b.From, b.To, b.Days, b.Mse, b.RwMse, b.RmsePct, b.DirAcc, trend))
	}
	sb.WriteString(fmt.Sprintf("  Самообученная калибровка смещения: тикеров с ненулевым профилем=%d\n", r.CalibTicked))
	sb.WriteString(fmt.Sprintf("  Сохранено: модель=%s\n             калибровка=%s\n", r.SavedModel, r.SavedCalib))
	return sb.String()
}
