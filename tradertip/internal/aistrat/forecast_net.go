package aistrat

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// forecast_net.go — отдельная нейросеть прогноза графика цены на странице ИИ-модуля.
//
// Это авторегрессионная двухслойная MLP (чистый Go без внешних зависимостей, как и
// остальной модуль): на вход — окно последних K относительных доходностей бара анализа,
// относительный уровень цены и признак времени суток (sin/cos); на выход — ожидаемая
// ДОХОДНОСТЬ следующего бара. Линия прогноза на день строится итеративно: на каждом
// шаге сеть смотрит на текущее окно (сначала реальные бары, затем уже предсказанные),
// возвращает ожидаемую доходность следующего бара, цена умножается на (1+r̂) с небольшой
// детерминированной вариацией — получается реалистичный авторегрессионный хвост до 00:00,
// учитывающий внутридневную динамику, моментум и время суток, а не просто гладкую
// траекторию к целевой цене. Обучается на накопленных анализа-барах из raw и хранится
// отдельной моделью models/forecast_net.json (не путать с GBM моделей рекомендаций).

const (
	fnetK          = 40        // размер входного окна доходностей
	fnetHidden     = 64        // нейронов скрытого слоя
	fnetIn         = fnetK + 3 // K доходностей + уровень + sin(t) + cos(t)
	fnetSampleCap  = 400000    // максимум обучающих примеров (контроль времени обучения)
	fnetEpochs     = 6
	fnetBatch      = 256
	fnetLR         = 0.01
	fnetHuberDelta = 0.01 // порог smooth-L1 (Huber) для потери: меньше норм. доходностей
)

// clipReturn ограничивает доходности, чтобы выбросы не раздували градиенты.
func clipReturn(r float64) float64 { return math.Max(-0.05, math.Min(0.05, r)) }

// clipLevel ограничивает относительный уровень цены относительно скользящей.
func clipLevel(v float64) float64 { return math.Max(-0.2, math.Min(0.2, v)) }

// fnet — параметры сети (веса и смещения двух слоёв).
type fnet struct {
	W1 [fnetHidden][fnetIn]float64
	B1 [fnetHidden]float64
	W2 [fnetHidden]float64
	B2 float64
}

// fnetSeed — фиксированная инициализация: обучение воспроизводимо и не зависит
// от глобального состояния math/rand.
const fnetSeed = 19870101

func newFnet() *fnet {
	m := &fnet{}
	rng := rand.New(rand.NewSource(fnetSeed))
	fan := math.Sqrt(fnetIn)
	for i := 0; i < fnetHidden; i++ {
		for j := 0; j < fnetIn; j++ {
			m.W1[i][j] = (rng.Float64()*2 - 1) / fan
		}
		m.B1[i] = (rng.Float64()*2 - 1) / fan
		m.W2[i] = (rng.Float64()*2 - 1) / math.Sqrt(float64(fnetHidden))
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
	var examples []fSampleIdx
outer:
	for si := range series {
		ser := series[si]
		for i := fnetK; i < len(ser.closes)-1; i++ {
			examples = append(examples, fSampleIdx{si: si, i: i})
			if len(examples) >= fnetSampleCap {
				break outer
			}
		}
		if len(examples) >= fnetSampleCap {
			break
		}
	}
	total := len(examples)
	if total == 0 {
		if log != nil {
			log("[forecast-net] предупреждение: нет данных для обучения")
		}
		return
	}
	logf := func(format string, a ...interface{}) {
		if log != nil {
			log(fmt.Sprintf(format, a...))
		}
	}
	rng := rand.New(rand.NewSource(fnetSeed + int64(total)))
	logf("[forecast-net] обучение: примеров=%d", total)
	for ep := 0; ep < fnetEpochs; ep++ {
		rng.Shuffle(total, func(a, b int) { examples[a], examples[b] = examples[b], examples[a] })
		var lossSum, nB float64
		for start := 0; start < total; start += fnetBatch {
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
}

// Константы стабилизации авторегрессионного прогноза. Чистое рекурсивное
// компаундирование одношаговой доходности «взрывает» путь: малый перекос сети
// умножается на сотни шагов (280 ₽ → 5000 ₽). Чтобы прогноз оставался разумным,
// придерживаемся двух приёмов:
//   - детренд: вычитаем скользящее среднее последних предсказаний сети — убираем
//     устойчивый тренд, оставляя колебания вокруг нуля;
//   - возвратность (mean-reversion): тянем накопленный log-возврат обратно к нулю
//     (т.е. к последней реальной цене), как у OU-процесса.
//
// Итог — реалистичный «дрейфующий» хвост в разумном диапазоне, а не улетающая линия.
const (
	fnetDetrendW = 12 // окно скользящего среднего для детренда
	// fnetMeanRev — сила возвратности прогнозной кривой к последней реальной цене.
	// Статистически лучший несмещённый прогноз будущей цены — текущая (случайное блуждание),
	// поэтому кривая должна «висит» вблизи неё, а не накапливать шум в произвольный уровень.
	// 0.03 давало установившееся отклонение уровня ≈ 4.1×шум («холмы коррелируют с реальным
	// графиком, но цена стоит на смещённом уровне»); 0.15 возвращает ~в 2.6 раза быстрее —
	// уровень держится ближе к последней цене, а холмы сохраняет (они от GARCH-текстуры шума).
	fnetMeanRev   = 0.15
	fnetMaxLogRet = 0.5 // жёсткая защита от переполнения exp
	// Стохастический шум прогноза. Вместо детерминированной синусоиды
	// (которая давала гладкую нереалистичную линию) используем GARCH-подобную
	// EWMA-дисперсию — за резким баром идут резкие бары (кластеры волатильности,
	// гетероскедастичность) — и инновации из распределения Стьюдента с малым
	// числом степеней свободы («толстые хвосты», редкие крупные скачки).
	fnetGarchLambda = 0.94 // память EWMA-дисперсии (0.94 — классика RiskMetrics)
	fnetTailDF      = 4.0  // степени свободы Student-t: толстые хвосты
	fnetNoiseScale  = 0.6  // масштаб шума относительно ГАРЧ-волатильности
	fnetNoiseCap    = 0.02 // кламп единичного шока, доля (2% за бар — уже экстремум)
)

// predictPath строит прогноз цены от последнего реального бара до endMin шагом stepMin:
// авторегрессионно подаёт окно в сеть, а стабилизированную доходность накапливает в
// лог-возврате от последней реальной цены.
//
// Шум стохастический (GARCH-кластеры + толстые хвосты), но ГПСЧ сидируется от
// (startMin, nTicker): прогноз выглядит как реальный рынок, но для одной и той же
// страницы/дня/тикера воспроизводится одинаково при перезагрузке (не «дрожит»).
func (m *fnet) predictPath(seedCloses []float64, seedMin []int, startMin, stepMin, endMin int, vol float64, nTicker int, calib *[24]float64) []fBar {
	capLen := len(seedCloses) + 64
	closes := make([]float64, len(seedCloses), capLen)
	copy(closes, seedCloses)
	mins := make([]int, len(seedMin), capLen)
	copy(mins, seedMin)
	out := make([]fBar, 0, (endMin-startMin+stepMin-1)/stepMin+1)
	seed := seedCloses[len(seedCloses)-1]
	// Шум детерминирован по АБСОЛЮТНОЙ минуте (а не по точке старта startMin): текстура
	// прогноза (холмы/доли) стабильна при сдвиге ползунка «at» — каждая минута имеет своё
	// фиксированное значение инновации, не зависящее от того, с какого момента начат
	// прогноз. Раньше ГПСЧ сеялся по startMin и малейший сдвиг точки построения
	// «перетасовывал» весь шумовой рисунок — прогноз резко менял структуру.
	raws := make([]float64, 0, fnetDetrendW) // окно «сырых» предсказаний для детренда
	logRet := 0.0
	varT := vol * vol // стартовая дисперсия — реализованная волатильность дня
	if varT <= 0 {
		varT = 1e-10
	}
	prevR := 0.0 // прошлая доходность (для EWMA-дисперсии)
	t := startMin
	for t < endMin {
		i := len(closes) - 1
		x := fnetFeaturesAt(closes, mins, i)
		r0 := clipReturn(m.predictReturn(&x))
		// вычитаем самообученное (walk-forward) систематическое смещение часа суток —
		// сеть учится на своих же ошибках и становится точнее (см. forecast_wserf.go).
		if calib != nil {
			h := t / 60
			if h >= 0 && h < 24 {
				r0 -= calib[h]
			}
		}
		raws = append(raws, r0)
		if len(raws) > fnetDetrendW {
			raws = raws[1:]
		}
		bias := 0.0
		for _, rr := range raws {
			bias += rr
		}
		bias /= float64(len(raws))
		// детренд (убираем устойчивый дрейф сети) + возвратность
		r := (r0 - bias) - fnetMeanRev*logRet
		// GARCH-подобный кластер волатильности: дисперсия наследует квадрат
		// прошлой доходности — после резкого бара дисперсия выросла (гетероскедастичность).
		varT = fnetGarchLambda*varT + (1-fnetGarchLambda)*prevR*prevR
		// Инновация минуты t детерминирована по (тикер, минута) — текстура стабильна при
		// сдвиге at; varT по-прежнему GARCH-наследует прошлый шок (кластеры сохраняются).
		trng := rand.New(rand.NewSource(int64(t)*2654435761 + int64(nTicker)*97 + fnetSeed))
		noise := studentT(trng, fnetTailDF) * math.Sqrt(varT) * fnetNoiseScale
		if noise > fnetNoiseCap {
			noise = fnetNoiseCap
		} else if noise < -fnetNoiseCap {
			noise = -fnetNoiseCap
		}
		prevR = r + noise
		logRet += prevR
		if logRet > fnetMaxLogRet {
			logRet = fnetMaxLogRet
		} else if logRet < -fnetMaxLogRet {
			logRet = -fnetMaxLogRet
		}
		price := seed * math.Exp(logRet)
		if price < 0 {
			price = 0
		}
		out = append(out, fBar{min: t, close: roundSig(price)})
		closes = append(closes, price)
		mins = append(mins, t)
		t += stepMin
	}
	return out
}

// studentT возвращает стандартизованную (Var≈1) реализацию распределения Стьюдента
// с df степенями свободы. Хвосты тяжелее гауссовых, поэтому в прогнозе появляются
// реалистичные редкие крупные скачки. Детерминированная последовательность за счёт
// передаваемого rng (см. predictPath).
func studentT(rng *rand.Rand, df float64) float64 {
	d := int(df)
	if d < 1 {
		d = 1
	}
	var s float64
	for i := 0; i < d; i++ {
		z := rng.NormFloat64()
		s += z * z
	}
	z := rng.NormFloat64()
	t := z / math.Sqrt(s/df)
	// нормируем к единичной дисперсии: Var(t) = df/(df-2)
	return t * math.Sqrt((df-2)/df)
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
	return os.WriteFile(path, b, 0o644)
}

// TrainForecastNet обучает нейросеть прогноза графика на накопленных анализа-барах из
// raw (файлы <год>/<месяц>/<день>/<тикер>.txt) и сохраняет модель в forecast_net.json.
// Возвращает число обучающих примеров. Запускается из aibackfill (или вручную).
// TrainForecastNet обучает нейросеть прогноза графика по ВСЕЙ накопленной истории raw
// (файлы <год>/<месяц>/<день>/<ticker>.txt) и сохраняет модель в forecast_net.json.
// Используется из aibackfill (--forecast-net) или вручную. Блокировку s.mu на время
// обучения НЕ берёт (чтение cfg безопасно: данные raw неизменны) — подмену модели
// короткой блокировкой делает buildForecastNet; вызов под s.mu дал бы дедлок.
func (s *AIStrategy) TrainForecastNet() (int, error) {
	return s.buildForecastNet(filepath.Join(s.cfg.BaseDir(), "raw"), time.Time{})
}

// RetrainForecastLive дообучает нейросеть прогноза графика в ЖИВОМ процессе после
// закрытия дня: берёт сырые данные за последние cfg.Model.ForecastRetrainDays (≤0 —
// вся история), переобучает сеть и сохраняет. Блокировку для swap берёт коротко
// внутри buildForecastNet; сам вызов не должен происходить под s.mu (см. CloseDay).
func (s *AIStrategy) RetrainForecastLive() (int, error) {
	days := s.cfg.Model.ForecastRetrainDays
	cut := time.Time{}
	if days > 0 {
		cut = time.Now().AddDate(0, 0, -days)
	}
	return s.buildForecastNet(filepath.Join(s.cfg.BaseDir(), "raw"), cut)
}

// buildForecastNet — общая сборка/обучение нейросети прогноза по raw-сериям не старше
// cutBefore (нулевое время — все данные). Хронологический train/val split (85/15),
// сохранение в forecast_net.json и подмена s.fnet короткой блокировкой s.mu.
// НЕ должен вызываться, пока вызывающий уже держит s.mu (иначе взаимоблокировка).
func (s *AIStrategy) buildForecastNet(rawDir string, cutBefore time.Time) (int, error) {
	var series []fSeries
	nSel := 0
	wErr := filepath.WalkDir(rawDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".txt") {
			return nil
		}
		ticker := strings.TrimSuffix(d.Name(), ".txt")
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
		closes, mins := analysisCloses(bars, s.cfg.AnalysisIntervalMin)
		if len(closes) > fnetK+1 {
			d := time.Time{}
			if len(bars) > 0 {
				d = bars[0].Bar.Time
			}
			if !cutBefore.IsZero() && d.Before(cutBefore) {
				return nil // вне окна живой дообучения
			}
			nSel++
			series = append(series, fSeries{closes: closes, mins: mins, date: d})
		}
		return nil
	})
	if wErr != nil {
		return 0, fmt.Errorf("обход %s: %v", rawDir, wErr)
	}
	if len(series) == 0 {
		return 0, fmt.Errorf("нет данных для обучения нейросети прогноза в %s", rawDir)
	}
	if !cutBefore.IsZero() {
		s.log(fmt.Sprintf("[forecast-net] живое дообучение: selected сырых дней=%d (raw=%s, от %s)",
			nSel, rawDir, cutBefore.Format("2006-01-02")))
	}
	s.log(fmt.Sprintf("[forecast-net] серий дней для обучения: %d (raw=%s)", len(series), rawDir))
	// Хронологический train/val split (НЕ случайный): сортируем серии по дате и
	// обучаемся на ранних 85%, валидируемся на поздних 15%. Так на отложенном
	// периоде оценивается реальная предсказательная способность без утечки данных
	// из будущего (временной ряд перемешивать нельзя).
	sort.SliceStable(series, func(a, b int) bool { return series[a].date.Before(series[b].date) })
	cut := len(series) * 85 / 100
	if cut < 1 {
		cut = 1
	}
	trainSeries := series[:cut]
	valSeries := series[cut:]
	m := newFnet()
	m.train(trainSeries, s.log)
	if len(valSeries) > 0 {
		mse, varRet, dirAcc, n := evalForecast(m, valSeries)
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
	if err := m.save(s.forecastNetPath()); err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.forecastMu.Lock()
	s.fnet = m
	s.forecastMu.Unlock()
	s.mu.Unlock()
	n := 0
	for _, se := range series {
		if l := len(se.closes) - fnetK - 1; l > 0 {
			n += l
		}
	}
	if n > fnetSampleCap {
		n = fnetSampleCap
	}
	if s.log != nil {
		s.log("[forecast-net] модель прогноза сохранена в " + s.forecastNetPath())
	}
	return n, nil
}

// load читает веса сети из JSON.
func (m *fnet) load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, m)
}

type fBar struct {
	min   int
	close float64
	lo    float64 // квантильный конус аналогов (0 — полосы нет)
	hi    float64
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
func evalForecast(m *fnet, series []fSeries) (mse, varRet, dirAcc float64, n int) {
	for si := range series {
		se := &series[si]
		for i := fnetK; i < len(se.closes)-1; i++ {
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
	return mse, varRet, dirAcc, n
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
