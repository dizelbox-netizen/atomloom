package aistrat

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// catchup.go — фоновое «догоняющее» размечание и дообучение нейросетей на старте.
//
// Задача: при запуске проверить, за какой период времени нейросети не дообучены
// (накоплены сырые дни raw, которые ещё не размечены и не попали в обучение), и в
// фоновом режиме разметить их и переобучить обе нейросети:
//
//	1. сначала — модель рекомендаций (GBM): находятся сырые дни в окне
//	   cfg.Model.CatchUpWindowDays, для которых нет размеченных точек (labeled/...);
//	   каждый такой день размечается (labelDay) и добавляется в датасет;
//	2. затем — модель переобучается с нуля по всему размеченному датасету
//	   (RetrainFromDisk → TrainBackfill, сохраняет model.json);
//	3. затем — нейросеть прогноза графика (forecast_net) дообучается по последним
//	   cfg.Model.ForecastRetrainDays сырым дням, и пересобираются профили «типичного»
//	   дня (shape). Всё — без блокировки живой работы (см. CatchUpRetrain ниже).
//
// Если недоученных дней нет — выводится короткая сверка и ничего лишнего не делается.

// CatchUpReport — итог фоновой сверки/дообучения на старте.
type CatchUpReport struct {
	From, To          string // период недоученных дней (пусто, если их нет)
	Days              int    // сколько недоученных дней разметили
	Labeled           int    // сколько всего размеченных точек добавлено
	ModelTrained      bool   // модель рекомендаций переобучена
	ForecastRetrained bool   // нейросеть прогноза дообучена
	CatchUpDone       bool   // проходил ли полный цикл (были ли недоученные дни)
}

// Summary — краткая строка-сводка сверки для лога/консоли.
func (r *CatchUpReport) Summary() string {
	if !r.CatchUpDone {
		return "стартовая сверка: недоученных дней нет — нейросети актуальны"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "стартовая сверка: недоученный период %s..%s (%d дней) → дообучение в фоне\n",
		r.From, r.To, r.Days)
	fmt.Fprintf(&sb, "  размечено точек: %d\n", r.Labeled)
	fmt.Fprintf(&sb, "  модель рекомендаций (GBM) переобучена: %v\n", r.ModelTrained)
	fmt.Fprintf(&sb, "  нейросеть прогноза графика дообучена: %v\n", r.ForecastRetrained)
	return sb.String()
}

// unlearnedRawDays находит сырые дни (даты) в окне [now-CatchUpWindowDays, now), у которых
// ещё НЕТ размеченных точек (labeled/<год>/<мес>/<день>/ нет файлов) и которые не помечены
// маркером «.covered» (ставится даже если точек в день не нашлось — чтобы не размечать
// каждый старт один и тот же «пустой» день). Текущий незакрытый день исключается.
func (s *AIStrategy) unlearnedRawDays() []time.Time {
	rawRoot, rerr := s.cfg.Dir("raw")
	if rerr != nil {
		return nil
	}
	labRoot, _ := s.cfg.Dir("labeled")
	win := s.cfg.Model.CatchUpWindowDays
	if win <= 0 {
		win = 90
	}
	cut := time.Now().AddDate(0, 0, -win)
	today := time.Now()

	var days []time.Time
	_ = filepath.WalkDir(rawRoot, func(path string, de fs.DirEntry, err error) error {
		if err != nil || !de.IsDir() {
			return nil
		}
		rel, rlerr := filepath.Rel(rawRoot, path)
		if rlerr != nil {
			return nil
		}
		parts := strings.Split(rel, "/")
		if len(parts) != 3 { // только год/месяц/день
			return nil
		}
		var y, mo, d int
		if _, e := fmt.Sscanf(parts[0], "%d", &y); e != nil {
			return nil
		}
		if _, e := fmt.Sscanf(parts[1], "%d", &mo); e != nil {
			return nil
		}
		if _, e := fmt.Sscanf(parts[2], "%d", &d); e != nil {
			return nil
		}
		date := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.Local)
		if date.Before(cut) || sameDay(date, today) {
			return nil
		}
		if dayCovered(labRoot, parts[0], parts[1], parts[2]) {
			return nil
		}
		days = append(days, date)
		return nil
	})
	sort.Slice(days, func(a, b int) bool { return days[a].Before(days[b]) })
	return days
}

// dayCovered истинна, если лабораторный каталог дня содержит файлы (есть размеченные
// точки) или маркер «.covered» (день уже обработан, даже если точек не нашлось).
func dayCovered(labRoot, y, m, d string) bool {
	dir := filepath.Join(labRoot, y, m, d)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	// каталог существует и непуст (или только маркер) — значит день обработан
	for range entries {
		return true // любой файл: .txt (точки) или .covered (маркер)
	}
	return false
}

// markDayCovered пишет маркер .covered в лабораторный каталог дня, чтобы день не
// размечался повторно на следующих стартаx (в т.ч. если точек в нём не находится).
func markDayCovered(labRoot string, date time.Time) {
	dir := filepath.Join(labRoot,
		fmt.Sprintf("%04d", date.Year()),
		fmt.Sprintf("%02d", int(date.Month())),
		fmt.Sprintf("%02d", date.Day()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, ".covered"), []byte{}, 0o644)
}

// CatchUpRetrain — фоновое «догоняющее» размечание и переобучение нейросетей на старте.
// Вызывается в горутине после Open(). Не блокирует живую торговлю: под s.mu только
// разметка недоученных дней (мутация датасета); переобучение модели — ВНЕ замка
// (RetrainFromDiskOffLock: fitBoost на полном датасете занимает минуты и под s.mu
// вешал рекомендации → watchdog убивал цикл, 02.10.2026 00:06); дообучение forecast_net
// и пересборку профилей делает ПОСЛЕ снятия блокировки (buildForecastNet/RetrainForecastLive
// сами берут s.mu для подмены, а refreshShapes — отдельный shapesLock).
func (s *AIStrategy) CatchUpRetrain() *CatchUpReport {
	rep := &CatchUpReport{}
	days := s.unlearnedRawDays()
	if len(days) == 0 {
		s.log("[aistrat] стартовая сверка: недоученных дней нет — нейросети актуальны")
		return rep
	}
	rep.CatchUpDone = true
	rep.Days = len(days)
	rep.From = days[0].Format("2006-01-02")
	rep.To = days[len(days)-1].Format("2006-01-02")
	s.log(fmt.Sprintf("[aistrat] стартовая сверка: недоученный период %s..%s (%d дней) → размечаю и дообучаю в фоне",
		rep.From, rep.To, len(days)))

	labRoot, _ := s.cfg.Dir("labeled")

	// Фаза 1: размечаем недоученные дни (raw → labeled) под s.mu (как CloseDay).
	s.mu.Lock()
	for _, day := range days {
		data, err := s.rec.getDayData(day)
		if err != nil {
			s.log(fmt.Sprintf("[aistrat] WARN сверка дня %s: %v", day.Format("2006-01-02"), err))
			continue
		}
		labeled := s.labelDay(day, data)
		if n := len(labeled); n > 0 {
			rep.Labeled += n
			if aerr := s.anl.AppendToDataset(labeled); aerr != nil {
				s.log(fmt.Sprintf("[aistrat] WARN датасет дня %s: %v", day.Format("2006-01-02"), aerr))
			}
			s.log(fmt.Sprintf("[aistrat] сверка: размечен день %s, точек=%d", day.Format("2006-01-02"), n))
		} else {
			s.log(fmt.Sprintf("[aistrat] сверка: день %s — точек для разметки нет", day.Format("2006-01-02")))
		}
		// Маркер «обработан» ставим всегда (даже без точек), чтобы не повторять каждый старт.
		markDayCovered(labRoot, day)
	}
	s.mu.Unlock()

	// Фаза 2: переобучаем модель рекомендаций по всему размеченному датасету — ВНЕ s.mu
	// (как trainAndValidate в CloseDay): обучается копия модели, s.mdl подменяется под
	// замком. Раньше обучение шло под замком и на большом датасете блокировало
	// RecommendationByTicker/recommendFrom на минуты — торговый цикл зависал, watchdog
	// завершал процесс (02.10.2026 00:06, стеки-цикла-20261003-000610.txt).
	if rep.Labeled > 0 {
		if nTr, nVal, eval := s.RetrainFromDiskOffLock(time.Time{}); nTr+nVal > 0 {
			rep.ModelTrained = true
			if eval != nil {
				s.log(fmt.Sprintf("[aistrat] сверка: переобучение train=%d val=%d | F1 buy=%.3f sell=%.3f",
					nTr, nVal, eval.F1Buy, eval.F1Sell))
			} else {
				s.log(fmt.Sprintf("[aistrat] сверка: переобучение train=%d val=%d", nTr, nVal))
			}
		} else {
			s.log("[aistrat] сверка: датасет после разметки пуст — модель не переобучалась")
		}
	}

	// Фаза 3: дообучение нейросети прогноза графика + пересборка профилей (ВНЕ s.mu).
	if rep.Labeled > 0 {
		if n, ferr := s.RetrainForecastLive(); ferr != nil {
			s.log(fmt.Sprintf("[aistrat] WARN сверка: дообучение прогноза: %v", ferr))
		} else if n > 0 {
			rep.ForecastRetrained = true
			s.log(fmt.Sprintf("[aistrat] сверка: нейросеть прогноза дообучена, примеров=%d", n))
		}
		s.refreshShapes()
	}
	s.log("[aistrat] стартовая сверка завершена: " + strings.TrimPrefix(rep.Summary(), "стартовая сверка:"))
	return rep
}
