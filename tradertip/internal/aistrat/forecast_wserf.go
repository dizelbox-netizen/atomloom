package aistrat

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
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
//	5. В конце модель переобучается на ВСЕЙ истории и сохраняется в forecast_net.json,
//	   а калибровка смещения — в forecast_calib.json (и подгружается в память, чтобы
//	   живой прогноз сразу вычитал выученное систематическое смещение). Печатается отчёт
//	   о том, как точность OOS менялась по блокам времени.

const (
	// calibMinN — минимум наблюдений на (тикер, час суток), чтобы считать смещение
	// статистически значимым; меньше — не трогаем (ноль), боремся с переобучением.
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

// fCalibStore — калибровка систематического смещения прогноза сети: средняя ошибка
// (прогноз − факт) по каждому (тикер, час суток), накопленная на отложенных днях
// walk-forward самообучения. При построении прогноза вычитается из выхода сети —
// убирает устойчивую ошибку (напр., сеть систематически переоценивает утренний ход).
type fCalibStore struct {
	Step int                    `json:"step"` // бар анализа, мин
	Per  map[string][24]float64 `json:"per"`  // по тикерам: [час суток]среднее смещение
}

// ForecastWalkReport — результат walk-forward самообучения: метрики по блокам времени,
// итоги по всему OOS-периоду и пути сохранённых артефактов.
type ForecastWalkReport struct {
	Tickers    int       `json:"tickers"`
	EvalDays   int       `json:"eval_days"`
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
	if step < 1 {
		step = 1
	}
	cut := today.AddDate(0, 0, -days)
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
	var out []wfDay
	walk := func(path string) {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, ".txt") {
			return
		}
		fd, ok := dayFromPath(path)
		if !ok || fd.Before(cut) || sameDay(fd, today) {
			return
		}
		ticker := strings.TrimSuffix(name, ".txt")
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return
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
			return
		}
		closes, mins := analysisCloses(bars, step)
		if len(closes) > fnetK+1 { // нужно хотя бы одно обучающее/проверочное окно
			out = append(out, wfDay{ticker: ticker, date: fd, closes: closes, mins: mins})
		}
	}
	err := filepath.WalkDir(rawRoot, func(path string, de os.DirEntry, e error) error {
		if de != nil && !de.IsDir() {
			walk(path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("обход raw для walk-forward: %v", err)
	}
	return out, nil
}

// wfAcc — накопитель метрик одного блока (и глобальных): одношаговые ошибки + смещение
// по (тикер, час) в k-ойт связи.
type wfAcc struct {
	mse, rw, dir float64
	n            int
	calSum       map[string]*[24]float64
	calCnt       map[string]*[24]int
}

func newWfAcc() *wfAcc {
	return &wfAcc{calSum: map[string]*[24]float64{}, calCnt: map[string]*[24]int{}}
}

// evalDayFnet прогоняет модель по дню (OOS): для каждого бара предсказывается доходность
// следующего шага и сравнивается с реальной (самоанализ «прогноз vs реальный график»).
func evalDayFnet(m *fnet, d wfDay, acc *wfAcc) {
	for i := fnetK; i < len(d.closes)-1; i++ {
		x := fnetFeaturesAt(d.closes, d.mins, i)
		p := m.predictReturn(&x)
		y := 0.0
		if d.closes[i] > 0 {
			y = clipReturn(d.closes[i+1]/d.closes[i] - 1)
		}
		diff := p - y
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
	daysList, err := collectForecastDays(rawDir, s.cfg.AnalysisIntervalMin, days, time.Now())
	if err != nil {
		return nil, err
	}
	if len(daysList) == 0 {
		return nil, fmt.Errorf("нет данных для walk-forward в %s", rawDir)
	}
	sort.SliceStable(daysList, func(a, b int) bool { return daysList[a].date.Before(daysList[b].date) })

	if warmupDays <= 0 {
		warmupDays = 120
	}
	if blockDays <= 0 {
		blockDays = 14
	}
	if retrainWindow < warmupDays {
		retrainWindow = warmupDays
	}
	logf := func(f string, a ...interface{}) {
		if s.log != nil {
			s.log(fmt.Sprintf(f, a...))
		}
	}

	// Стартовая модель на первых warmupDays днях (мин. 30 серий, иначе добираем вперёд).
	toFSeries := func(d wfDay) fSeries {
		return fSeries{closes: d.closes, mins: d.mins, date: d.date}
	}
	warmupCut := daysList[0].date.AddDate(0, 0, warmupDays)
	train := make([]fSeries, 0, warmupDays*2)
	var rest []wfDay
	for _, d := range daysList {
		if d.date.Before(warmupCut) {
			train = append(train, toFSeries(d))
		} else {
			rest = append(rest, d)
		}
	}
	if len(train) < 30 {
		need := 30 - len(train)
		if need > len(rest) {
			need = len(rest)
		}
		for _, d := range rest[:need] {
			train = append(train, toFSeries(d))
		}
		rest = rest[need:]
	}

	m := newFnet()
	m.train(train, s.log)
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
		acc := newWfAcc()
		for _, d := range bl.days {
			evalDayFnet(m, d, acc)
		}
		mse, rw, dir := 0.0, 0.0, 0.0
		if acc.n > 0 {
			mse, rw, dir = acc.mse/float64(acc.n), acc.rw/float64(acc.n), acc.dir/float64(acc.n)
		}
		rep.Blocks = append(rep.Blocks, FwBlock{
			From:     bl.days[0].date.Format("2006-01-02"),
			To:       bl.days[len(bl.days)-1].date.Format("2006-01-02"),
			Days:     len(bl.days),
			Examples: acc.n,
			Mse:      mse, RwMse: rw, DirAcc: dir, RmsePct: math.Sqrt(mse) * 100,
		})
		totMse += acc.mse
		totRw += acc.rw
		totDir += acc.dir
		rep.Examples += acc.n
		rep.EvalDays += len(bl.days)
		mergeCalib(acc)
		logf("[forecast-wself] блок %d/%d (%s..%s): дней=%d примеров=%d val MSE=%.7f rw=%.7f dir=%.3f",
			bi+1, len(blocks), bl.days[0].date.Format("2006-01-02"), bl.days[len(bl.days)-1].date.Format("2006-01-02"),
			len(bl.days), acc.n, mse, rw, dir)

		// САМООБУЧЕНИЕ: впитываем блок и переобучаем на скользящем окне.
		blockCut := bl.days[len(bl.days)-1].date.AddDate(0, 0, -retrainWindow)
		for _, d := range bl.days {
			train = append(train, toFSeries(d))
		}
		kept := make([]fSeries, 0, len(train))
		for _, f := range train {
			if !f.date.Before(blockCut) {
				kept = append(kept, f)
			}
		}
		train = kept
		m2 := newFnet()
		m2.train(train, s.log)
		m = m2
		logf("[forecast-wself]   день блока впитан: окно обучения=%d серий → сеть переобучена", len(train))
	}

	rep.BlockCount = len(blocks)
	if rep.Examples > 0 {
		rep.TotalMse = totMse / float64(rep.Examples)
		rep.TotalRwMse = totRw / float64(rep.Examples)
		rep.TotalDir = totDir / float64(rep.Examples)
	}

	// Финальное переобучение на ВСЕЙ истории (для живой модели) и сохранение.
	final := make([]fSeries, 0, len(daysList))
	for _, d := range daysList {
		final = append(final, toFSeries(d))
	}
	finM := newFnet()
	finM.train(final, s.log)
	if err := finM.save(s.forecastNetPath()); err != nil {
		return nil, fmt.Errorf("сохранить самообученную сеть: %v", err)
	}

	// Калибровка смещения: средняя ошибка (прогноз−факт) по (тикер, час).
	store := &fCalibStore{Step: s.cfg.AnalysisIntervalMin, Per: map[string][24]float64{}}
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
	if err := s.saveCalib(store); err != nil {
		return nil, fmt.Errorf("сохранить калибровку: %v", err)
	}

	s.mu.Lock()
	s.forecastMu.Lock()
	s.fnet = finM
	s.fCalib = store
	s.forecastMu.Unlock()
	s.mu.Unlock()
	rep.CalibTicked = calibTicked
	rep.SavedModel = s.forecastNetPath()
	rep.SavedCalib = s.calibPath()
	return rep, nil
}

// uniqueTickerCount возвращает число уникальных тикеров в списке дней.
func uniqueTickerCount(days []wfDay) int {
	seen := map[string]bool{}
	for _, d := range days {
		seen[d.ticker] = true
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

// saveCalib пишет калибровку смещения в JSON.
func (s *AIStrategy) saveCalib(c *fCalibStore) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.calibPath(), b, 0o644)
}

// loadCalib читает калибровку смещения из JSON (nil при отсутствии файла/ошибке).
// ВНИМАНИЕ: вызывается только из Open(), который уже держит s.mu (запись), поэтому
// блокировку ЗДЕСЬ НЕ БЕРЁМ — иначе самоблокировка (RWMutex не реентерабелен).
func (s *AIStrategy) loadCalib() error {
	c := &fCalibStore{}
	b, err := os.ReadFile(s.calibPath())
	if err != nil {
		return err // файла нет — это нормально для свежего запуска
	}
	if err := json.Unmarshal(b, c); err != nil {
		return err
	}
	// fCalib читается прогнозом (calibRead из ForecastAt) под forecastMu.RLock.
	s.forecastMu.Lock()
	s.fCalib = c
	s.forecastMu.Unlock()
	return nil
}

// calibFor возвращает профиль смещения по часам для тикера (nil, если нет/мало данных).
// Значение-копия: указатель безопасен после выхода из блокировки.
func (s *AIStrategy) calibFor(ticker string) *[24]float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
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
