package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

// forecast_net.go — отдельная нейросеть прогноза графика цены на странице ИИ-модуля.
//
// Это авторегрессионная двухслойная MLP (чистый Go без внешних зависимостей, как и
// остальной модуль): на вход — окно последних K относительных доходностей бара анализа,
// относительный уровень цены и признак времени суток (sin/cos); на выход — ожидаемая
// ДОХОДНОСТЬ следующего бара. Линия прогноза на день строится итеративно: на каждом
// шаге сеть смотрит на текущее окно (сначала реальные бары, затем уже предсказанные),
// возвращает ожидаемую простую доходность следующего бара, цена умножается на (1+r̂).
// Искусственные шоки и detrend в центральную кривую не добавляются.
// Сеть обучается на накопленных анализа-барах из raw и хранится
// в согласованном forecast-store (legacy: models/forecast_net.json).

const (
	fnetK           = 40        // размер входного окна доходностей
	fnetHidden      = 64        // нейронов скрытого слоя
	fnetIn          = fnetK + 3 // K доходностей + уровень + sin(t) + cos(t)
	fnetSampleCap   = 400000    // максимум обучающих примеров (контроль времени обучения)
	fnetEpochs      = 6
	fnetBatch       = 256
	fnetLR          = 0.01
	fnetHuberDelta  = 0.01 // порог smooth-L1 (Huber) для потери: меньше норм. доходностей
	fnetReturnLimit = 0.05
)

// clipReturn ограничивает доходности, чтобы выбросы не раздували градиенты.
func clipReturn(r float64) float64 { return math.Max(-fnetReturnLimit, math.Min(fnetReturnLimit, r)) }

// clipLevel ограничивает относительный уровень цены относительно скользящей.
func clipLevel(v float64) float64 { return math.Max(-0.2, math.Min(0.2, v)) }

// fnet — параметры сети (веса и смещения двух слоёв).
type fnet struct {
	W1  [fnetHidden][fnetIn]float64
	B1  [fnetHidden]float64
	W2  [fnetHidden]float64
	B2  float64
	Fit *ForecastFitLineage `json:"fit,omitempty"`
}

// fnetSeed — фиксированная инициализация: обучение воспроизводимо и не зависит
// от глобального состояния math/rand.
const fnetSeed = 19870101

func newFnet() *fnet {
	return initializeFnet(false)
}

func initializeFnet(legacyOutput bool) *fnet {
	m := &fnet{}
	rng := rand.New(rand.NewSource(fnetSeed))
	fan := math.Sqrt(fnetIn)
	for i := 0; i < fnetHidden; i++ {
		for j := 0; j < fnetIn; j++ {
			m.W1[i][j] = (rng.Float64()*2 - 1) / fan
		}
		m.B1[i] = (rng.Float64()*2 - 1) / fan
		// Preserve the hidden-layer draws in both versions. The previous output
		// weights are needed to reconstruct already published calibrations.
		outputDraw := rng.Float64()
		if legacyOutput {
			m.W2[i] = (outputDraw*2 - 1) / math.Sqrt(float64(fnetHidden))
		}
	}
	return m
}

func (m *fnet) forward(x *[fnetIn]float64) (float64, [fnetHidden]float64) {
	var h [fnetHidden]float64
	var o float64
	for i := 0; i < fnetHidden; i++ {
		z := m.B1[i]
		for j := 0; j < fnetIn; j++ {
			z += m.W1[i][j] * x[j]
		}
		h[i] = math.Tanh(z)
		o += m.W2[i] * h[i]
	}
	o += m.B2
	return o, h
}

// predictReturn — ожидаемая доходность следующего бара для признаков x.
func (m *fnet) predictReturn(x *[fnetIn]float64) float64 {
	o, _ := m.forward(x)
	return o
}

// fSeries — закрытия анализа дня одного тикера + минуты с начала суток каждого бара.
// date — дата серии (для хронологического train/val разделения без утечки данных).
type fSeries struct {
	closes []float64
	mins   []int
	date   time.Time
}

// train обучает сеть на наборе серий закрытий анализа (каждая — дня одного тикера).
// Признаки строятся на лету (память не расходуем на хранение векторов), по мини-батчам
// стохастического градиентного спуска по среднеквадратичной ошибке доходности.
func (m *fnet) train(series []fSeries, log func(string)) {
	_ = m.trainContext(context.Background(), series, log)
}

func (m *fnet) trainContext(ctx context.Context, series []fSeries, log func(string)) error {
	return m.trainWithAlgorithm(ctx, series, log, forecastAlgorithmHash())
}

func (m *fnet) trainWithAlgorithm(ctx context.Context, series []fSeries, log func(string), algorithm string) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	// Any change of weights invalidates the preceding input/weight binding.
	m.Fit = nil
	examples := make([]fSampleIdx, 0, forecastSampleCount(series))
	for _, span := range forecastSampleSpans(len(series), func(i int) int { return len(series[i].closes) }, fnetSampleCap, algorithm == forecastAlgorithmHash()) {
		if err := workCheck(ctx); err != nil {
			return err
		}
		start := fnetK + span.offset
		for i := start; i < start+span.count; i++ {
			examples = append(examples, fSampleIdx{si: span.series, i: i})
		}
	}
	total := len(examples)
	if total == 0 {
		if log != nil {
			log("[forecast-net] предупреждение: нет данных для обучения")
		}
		return nil
	}
	logf := func(format string, a ...interface{}) {
		if log != nil {
			log(fmt.Sprintf(format, a...))
		}
	}
	rng := rand.New(rand.NewSource(fnetSeed + int64(total)))
	logf("[forecast-net] обучение: примеров=%d", total)
	for ep := 0; ep < fnetEpochs; ep++ {
		if err := workCheck(ctx); err != nil {
			return err
		}
		rng.Shuffle(total, func(a, b int) { examples[a], examples[b] = examples[b], examples[a] })
		var lossSum, nB float64
		for start := 0; start < total; start += fnetBatch {
			if err := workCheck(ctx); err != nil {
				return err
			}
			end := start + fnetBatch
			if end > total {
				end = total
			}
			n := end - start
			var dW1 [fnetHidden][fnetIn]float64
			var dB1 [fnetHidden]float64
			var dW2 [fnetHidden]float64
			var dB2 float64
			var lsum float64
			for k := start; k < end; k++ {
				se := &series[examples[k].si]
				x := fnetFeatures(se, examples[k].i)
				y := nextReturn(se, examples[k].i)
				o, h := m.forward(&x)
				// Smooth-L1 (Huber): устойчив к выбросам (гэпы, панические бары) —
				// в отличие от MSE, не штрафует их квадратично и не «раздувает»
				// градиент, чтобы сеть не гналась за аномалиями цены.
				diff := o - y
				var d, lv float64
				switch {
				case diff > fnetHuberDelta:
					d = fnetHuberDelta
					lv = fnetHuberDelta * (diff - 0.5*fnetHuberDelta)
				case diff < -fnetHuberDelta:
					d = -fnetHuberDelta
					lv = fnetHuberDelta * (-diff - 0.5*fnetHuberDelta)
				default:
					d = diff
					lv = 0.5 * diff * diff
				}
				lsum += lv
				dB2 += d
				for j := 0; j < fnetHidden; j++ {
					dW2[j] += d * h[j]
					dj := d * m.W2[j] * (1 - h[j]*h[j])
					dB1[j] += dj
					for c := 0; c < fnetIn; c++ {
						dW1[j][c] += dj * x[c]
					}
				}
			}
			inv := 1 / float64(n)
			for j := 0; j < fnetHidden; j++ {
				m.B1[j] -= fnetLR * dB1[j] * inv
				m.W2[j] -= fnetLR * dW2[j] * inv
				for c := 0; c < fnetIn; c++ {
					m.W1[j][c] -= fnetLR * dW1[j][c] * inv
				}
			}
			m.B2 -= fnetLR * dB2 * inv
			lossSum += lsum
			nB++
		}
		if nB > 0 {
			logf("[forecast-net] эпоха %d/%d: mse=%.6f", ep+1, fnetEpochs, lossSum/nB/float64(fnetBatch))
		}
	}
	logf("[forecast-net] обучение завершено: примеров=%d", total)
	return workCheck(ctx)
}

// Numerical overflow guard, not an admission limit or forecast of market risk.
const fnetMaxLogRet = 0.5

func (m *fnet) forecastDay(day time.Time, closes []float64, minutes []int, step int, bias *[24]float64) []ForecastPoint {
	if len(minutes) == 0 {
		return nil
	}
	start := minutes[len(minutes)-1] + step
	return forecastPoints(day, step, m.predictPath(closes, minutes, start, step, 24*60, 0, 0, bias))
}

// predictPath recursively applies the network's calibrated simple return, in
// the same units as nextReturn. It is a model-implied central path, not a
// stochastic scenario, a distributional expectation or evidence of trading edge.
// The two legacy texture arguments remain for package-call compatibility and
// do not affect the expected path. Measured calibration uses the feature hour.
func (m *fnet) predictPath(seedCloses []float64, seedMin []int, startMin, stepMin, endMin int, _ float64, _ int, calib *[24]float64) []fBar {
	if m == nil || len(seedCloses) == 0 || len(seedCloses) != len(seedMin) || stepMin <= 0 || startMin < 0 || startMin >= endMin || endMin > 1440 {
		return nil
	}
	for _, price := range seedCloses {
		if !coreFinite(price) || price <= 0 {
			return nil
		}
	}
	closes := append([]float64(nil), seedCloses...)
	mins := append([]int(nil), seedMin...)
	out := make([]fBar, 0, (endMin-startMin+stepMin-1)/stepMin)
	seed := closes[len(closes)-1]
	logRet := 0.0
	saturated := false
	for minute := startMin; minute < endMin; minute += stepMin {
		anchor := len(closes) - 1
		x := fnetFeaturesAt(closes, mins, anchor)
		r := m.predictReturn(&x)
		if !coreFinite(r) {
			return nil
		}
		if calib != nil {
			hour := mins[anchor] / 60
			if hour >= 0 && hour < len(calib) {
				if !coreFinite(calib[hour]) {
					return nil
				}
				r -= calib[hour]
			}
		}
		if !coreFinite(r) {
			return nil
		}
		// Preserve the existing per-step ±5% clip and cumulative ±.5 log cap.
		// log1p converts the trained SIMPLE return before accumulating in log space.
		logRet += math.Log1p(clipReturn(r))
		saturated = saturated || math.Abs(r) >= fnetReturnLimit || math.Abs(logRet) >= fnetMaxLogRet
		logRet = clampF(logRet, -fnetMaxLogRet, fnetMaxLogRet)
		price := seed * math.Exp(logRet)
		if !coreFinite(price) || price <= 0 {
			return nil
		}
		out = append(out, fBar{min: minute, close: roundSig(price), networkSaturated: saturated})
		closes, mins = append(closes, price), append(mins, minute)
	}
	return out
}

// ---- хранение/загрузка ----

// forecastModelFile — имя файла модели прогноза внутри подкаталога models.
const forecastModelFile = "forecast_net.json"

// save сохраняет веса сети в JSON.
func (m *fnet) save(path string) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err := parseForecastNetwork(b); err != nil {
		return err
	}
	return durablefile.Write(path, b, 0600)
}

// TrainForecastNet обучает нейросеть прогноза графика на накопленных анализа-барах из
// raw (файлы <год>/<месяц>/<день>/<тикер>.txt) и сохраняет согласованный снимок.
// Возвращает число обучающих примеров. Запускается из aibackfill (или вручную).
// TrainForecastNet обучает нейросеть прогноза графика по ВСЕЙ накопленной истории raw
// (файлы <год>/<месяц>/<день>/<ticker>.txt) и сохраняет модель в forecast-store.
// Используется из aibackfill (--forecast-net) или вручную. Блокировку s.mu на время
// обучения НЕ берёт (чтение cfg безопасно: данные raw неизменны) — подмену модели
// короткой блокировкой делает buildForecastNet; вызов под s.mu дал бы дедлок.
func (s *AIStrategy) TrainForecastNet() (int, error) {
	return s.TrainForecastNetContext(context.Background())
}

// RetrainForecastLive дообучает нейросеть прогноза графика в ЖИВОМ процессе после
// закрытия дня: берёт сырые данные за последние cfg.Model.ForecastRetrainDays (≤0 —
// вся история), переобучает сеть и сохраняет. Блокировку для swap берёт коротко
// внутри buildForecastNet; сам вызов не должен происходить под s.mu (см. CloseDay).
func (s *AIStrategy) RetrainForecastLive() (int, error) {
	return s.RetrainForecastLiveContext(context.Background())
}

// buildForecastNet — общая сборка/обучение нейросети прогноза по raw-сериям не старше
// cutBefore (нулевое время — все завершённые дни). Train/val split (85/15 по датам),
// атомарное сохранение набора параметров и подмена под forecastMu.
// НЕ должен вызываться, пока вызывающий уже держит s.mu (иначе взаимоблокировка).
func (s *AIStrategy) buildForecastNet(rawDir string, cutBefore time.Time) (int, error) {
	return s.buildForecastNetContext(context.Background(), rawDir, cutBefore)
}

func (s *AIStrategy) buildForecastNetContext(ctx context.Context, rawDir string, cutBefore time.Time) (int, error) {
	samples, _, err := s.fitForecastNetContext(ctx, rawDir, cutBefore, "")
	return samples, err
}

// Explicit offline training may pass a pinned input ID to use automatic review.
func (s *AIStrategy) fitForecastNetContext(ctx context.Context, rawDir string, cutBefore time.Time, expectedInputID string) (int, *ForecastUpdateReview, error) {
	update, err := s.beginForecastFitContext(ctx, rawDir)
	if err != nil {
		return 0, nil, err
	}
	defer update.close()
	days, inputs, err := readForecastInputsContext(ctx, rawDir, s.cfg.AnalysisIntervalMin, cutBefore, time.Now())
	if err != nil {
		return 0, nil, err
	}
	if expectedInputID != "" && expectedInputID != inputs.ID() {
		return 0, nil, fmt.Errorf("forecast source changed across phase")
	}
	return update.fitInputsContext(ctx, rawDir, days, inputs, expectedInputID != "")
}

// Fit the exact series already parsed for this work item. The source can
// change while the fit runs, so verify it again before accepting the result.
func (s *AIStrategy) fitForecastInputsContext(ctx context.Context, rawDir string, days []wfDay, inputs HistoricalInputReport, automatic bool) (int, *ForecastUpdateReview, error) {
	update, err := s.beginForecastFitContext(ctx, rawDir)
	if err != nil {
		return 0, nil, err
	}
	defer update.close()
	return update.fitInputsContext(ctx, rawDir, days, inputs, automatic)
}

func (s *AIStrategy) beginForecastFitContext(ctx context.Context, rawDir string) (*forecastUpdate, error) {
	if filepath.Clean(rawDir) == filepath.Join(s.cfg.BaseDir(), "raw") {
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return nil, err
		}
	}
	return s.beginForecastUpdateContext(ctx)
}

func (update *forecastUpdate) fitInputsContext(ctx context.Context, rawDir string, days []wfDay, inputs HistoricalInputReport, automatic bool) (int, *ForecastUpdateReview, error) {
	verifyInputs := verifyHistoricalInputs
	if automatic {
		verifyInputs = verifyForecastSelection
	}
	return update.fitVerifiedInputsContext(ctx, rawDir, days, inputs, automatic, verifyInputs)
}

func (update *forecastUpdate) fitVerifiedInputsContext(ctx context.Context, rawDir string, days []wfDay, inputs HistoricalInputReport, automatic bool, verifyInputs func(context.Context, string, HistoricalInputReport) error) (int, *ForecastUpdateReview, error) {
	s := update.s
	if len(days) == 0 && !automatic {
		return 0, nil, fmt.Errorf("нет завершённых непрерывных серий для обучения прогноза")
	}
	series := make([]fSeries, 0, len(days))
	for _, d := range days {
		series = append(series, fSeries{closes: d.closes, mins: d.mins, date: d.date})
	}
	var trainSeries, valSeries []fSeries
	method := "chronological_85_15_dates"
	if automatic {
		trainSeries, valSeries = splitForecastReviewSeries(series, s.cfg.AnalysisIntervalMin)
		method = automaticForecastFitMethod
	} else {
		trainSeries, valSeries = splitForecastSeries(series)
	}
	s.log(fmt.Sprintf("[forecast-net] завершённых непрерывных серий: train=%d val=%d; разделение по датам MSK", len(trainSeries), len(valSeries)))
	m := newFnet()
	if err := m.trainContext(ctx, trainSeries, s.log); err != nil {
		return 0, nil, err
	}
	var review *ForecastUpdateReview
	if automatic {
		var err error
		review, err = reviewForecastCandidate(ctx, m, valSeries, s.cfg.AnalysisIntervalMin, inputs.ID())
		if err != nil {
			return 0, nil, err
		}
		if review.keepCurrent() {
			if err := verifyInputs(ctx, rawDir, inputs); err != nil {
				return 0, nil, err
			}
			review.StoreID = update.base.id
			review.Retained = update.base.network != nil
			return 0, review, nil
		}
	} else if len(valSeries) > 0 {
		mse, varRet, dirAcc, n, err := evalForecastContext(ctx, m, valSeries)
		if err != nil {
			return 0, nil, err
		}
		// varRet — «дисперсия доходностей» = MSE baseline «random walk» (прогноз 0,
		// т.е. цена не меняется). mse < varRet означает, что сеть бьёт random walk.
		s.log(fmt.Sprintf("[forecast-net] валидация на отложенном периоде (последние %d серий): примеров=%d",
			len(valSeries), n))
		if n > 0 {
			beat := "да"
			if mse >= varRet {
				beat = "НЕТ (random walk лучше/равен)"
			}
			s.log(fmt.Sprintf("[forecast-net]   val MSE=%.7f random-walk MSE=%.7f → сеть бьёт random walk: %s",
				mse, varRet, beat))
			s.log(fmt.Sprintf("[forecast-net]   directional accuracy=%.3f (случай → 0.50)", dirAcc))
		}
	}
	// A newly trained network cannot inherit a calibration for older weights.
	fit, err := captureForecastFit(m, method, forecastAlgorithmHash(), inputs, days[:len(trainSeries)], days[len(trainSeries):])
	if err != nil {
		return 0, nil, err
	}
	m.Fit = fit
	if err := verifyInputs(ctx, rawDir, inputs); err != nil {
		return 0, nil, err
	}
	stored, err := update.commitContext(ctx, m, nil, update.base.shapeCalibration)
	if err != nil {
		return 0, nil, err
	}
	n := forecastSampleCount(trainSeries)
	if s.log != nil {
		s.log("[forecast-net] модель прогноза сохранена: " + stored.path(stored.manifest.Network))
	}
	if review != nil {
		review.StoreID = stored.id
	}
	return n, review, nil
}

// load читает веса сети из JSON.
func (m *fnet) load(path string) error {
	b, err := trainingRead(path, trainingMaxBytes)
	if err != nil {
		return err
	}
	parsed, err := parseForecastNetwork(b)
	if err != nil {
		return err
	}
	*m = *parsed
	return nil
}

type fBar struct {
	amplitude        forecastAmplitude // immutable diagnostic components; absent on network-only paths
	min              int
	close            float64
	lo               float64 // квантильный конус аналогов (0 — полосы нет)
	hi               float64
	networkSaturated bool
}

// fSampleIdx — указатель на обучающий пример: серия + позиция.
type fSampleIdx struct {
	si int
	i  int
}

// nextReturn — реальная доходность баров i → i+1.
func nextReturn(se *fSeries, i int) float64 {
	if se.closes[i] > 0 {
		return clipReturn(se.closes[i+1]/se.closes[i] - 1)
	}
	return 0
}

// evalForecast считает метрики одношагового прогноза на отложенных сериях:
//   - mse    — среднеквадратичная ошибка предсказанной доходности (return);
//   - varRet — «дисперсия» доходностей = MSE тривиального baseline «random walk»,
//     который предсказывает нулевое изменение цены (следующее значение = текущее);
//   - dirAcc — доля совпавших знаков (directional accuracy), случай → 0.50.
//
// Если mse < varRet — сеть предсказывает движение лучше, чем «цена не изменится».
func evalForecast(m *fnet, series []fSeries) (float64, float64, float64, int) {
	a, b, c, n, _ := evalForecastContext(context.Background(), m, series)
	return a, b, c, n
}

func evalForecastContext(ctx context.Context, m *fnet, series []fSeries) (mse, varRet, dirAcc float64, n int, err error) {
	for si := range series {
		se := &series[si]
		for i := fnetK; i < len(se.closes)-1; i++ {
			if err := workCheck(ctx); err != nil {
				return 0, 0, 0, 0, err
			}
			x := fnetFeatures(se, i)
			p := m.predictReturn(&x)
			y := nextReturn(se, i)
			d := p - y
			mse += d * d
			varRet += y * y
			if (p >= 0 && y >= 0) || (p < 0 && y < 0) {
				dirAcc++
			}
			n++
		}
	}
	if n > 0 {
		mse /= float64(n)
		varRet /= float64(n)
		dirAcc /= float64(n)
	}
	return mse, varRet, dirAcc, n, workCheck(ctx)
}

// fnetFeatures строит входной вектор для позиции i серии.
func fnetFeatures(se *fSeries, i int) [fnetIn]float64 {
	return fnetFeaturesAt(se.closes, se.mins, i)
}

// fnetFeaturesAt строит вектор по массивам закрытий и минут для позиции i.
func fnetFeaturesAt(closes []float64, mins []int, i int) [fnetIn]float64 {
	var x [fnetIn]float64
	for k := 0; k < fnetK; k++ {
		j := i - (fnetK - 1 - k)
		if j < 0 {
			j = 0
		}
		var r float64
		if j > 0 && closes[j-1] > 0 {
			r = closes[j]/closes[j-1] - 1
		}
		x[k] = clipReturn(r)
	}
	// относительный уровень цены к среднему последних K закрытий
	start := i - fnetK + 1
	if start < 0 {
		start = 0
	}
	sum := 0.0
	for j := start; j <= i; j++ {
		sum += closes[j]
	}
	mean := sum / float64(i-start+1)
	lvl := 0.0
	if mean > 0 {
		lvl = (closes[i] - mean) / mean
	}
	x[fnetK] = clipLevel(lvl)
	min := mins[i]
	x[fnetK+1] = math.Sin(2 * math.Pi * float64(min) / 1440)
	x[fnetK+2] = math.Cos(2 * math.Pi * float64(min) / 1440)
	return x
}
