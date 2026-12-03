package aistrat

import (
	"context"
	"fmt"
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
	RelabelCompletedFiles int                   `json:"relabel_completed_files,omitempty"`
	RelabelTotalFiles     int                   `json:"relabel_total_files,omitempty"`
	RelabelStageID        string                `json:"relabel_stage_id,omitempty"`
	CalibrationPublished  string                `json:"calibration_published,omitempty"`
	ForecastReview        *ForecastUpdateReview `json:"forecast_review,omitempty"`
	Phase                 string
	PlannedDays           int
	RemainingDays         int
	Usage                 WorkUsage
	ResourceDeferred      bool
	WorkflowComplete      bool
	ShapesRefreshed       bool
	Published             bool
	PendingPhases         []string
	RawSourceSHA256       string
	RawSourceFiles        int
	Error                 string
	workError             error
	From, To              string // период недоученных дней (пусто, если их нет)
	Days                  int    // сколько недоученных дней разметили
	Labeled               int    // сколько всего размеченных точек добавлено
	ModelTrained          bool   // модель рекомендаций переобучена
	ForecastRetrained     bool   // нейросеть прогноза дообучена
	CatchUpDone           bool   // проходил ли полный цикл (были ли недоученные дни)
}

// Summary — краткая строка-сводка сверки для лога/консоли.
func (r *CatchUpReport) Summary() string {
	if r.Error != "" {
		return "стартовая сверка не завершена: " + r.Error
	}
	if r.WorkflowComplete {
		return fmt.Sprintf("фоновая сверка завершена: классификатор обновлён=%v, прогноз обновлён=%v, профили пересобраны=%v; это не допуск к торговле", r.ModelTrained, r.ForecastRetrained, r.ShapesRefreshed)
	}
	if r.RemainingDays > 0 {
		return fmt.Sprintf("фоновая сверка: обработано %d дней, осталось %d; следующий пакет сохраняет правила валидации", r.Days, r.RemainingDays)
	}
	if !r.CatchUpDone {
		return "стартовая сверка: необработанных дней не найдено; это не подтверждает актуальность всех прогнозных моделей"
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
	days, err := s.unlearnedRawDaysChecked()
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR проверка покрытия: %v", err))
	}
	return days
}

func (s *AIStrategy) unlearnedRawDaysChecked() ([]time.Time, error) {
	view, err := readTrainingSnapshot(s.cfg)
	if err != nil {
		return nil, err
	}
	return s.unlearnedRawDaysFromSnapshot(context.Background(), view, time.Now())
}

// CatchUpRetrain preserves the legacy entry point while using the configured
// workload budget, durable phase receipts and cancellable detached fitting.
// Atomic publication/acknowledgement critical sections finish once committed.

func (s *AIStrategy) CatchUpRetrain() *CatchUpReport {
	return s.CatchUpRetrainContext(context.Background())
}
