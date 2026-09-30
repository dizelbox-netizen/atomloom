// Package aistrat — автономный ИИ-модуль торговли акциями: сбор данных в реальном
// времени (Блок 1), последневный анализ и разметка (Блок 2), модель машинного
// обучения (Блок 3) и интеграция в движок как отдельная стратегия (Блоки 4/5).
//
// Модуль работает параллельно существующим стратегиям на 5-минутном интервале,
// собирает OHLCV + 14 индикаторов + выходы всех стратегий, учится находить
// оптимальные точки входа/выхода и выдаёт рекомендации с уверенностью (confidence).
//
// Архитектура внутри пакета:
//   - Config      — конфигурация (файл JSON, все параметры вынесены).
//   - DataRecorder — сбор и запись баров за день (Блок 1).
//   - DayAnalyzer  — последневный анализ, разметка, отчёт (Блок 2).
//   - TradingModel — признаки + градиентный бустинг (чистый Go, Блок 3).
//   - AIStrategy   — тонкая обёртка-стратегия, вызываемая движком на каждый бар.
//
// Интеграционные точки существующей программы (см. engine_cycle.go и web.go):
//   - движок зовёт AIStrategy.OnBar(quote) для каждого тикера в Cycle — там идёт
//     запись бара и предсказание;
//   - web-дашборд регистрирует страницу /ai-strategy с графиками точек входа/выхода
//     (см. web.go — маршруты добавляются в d.mux).
package aistrat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultConfig возвращает конфигурацию модуля со значениями по умолчанию из ТЗ.
func DefaultConfig() Config {
	return Config{
		Timeframe: "5m",
		DataDir:   "./ai_strategy_data",
		// Бар АНАЛИЗА/разметки (мин). Сбор сырых данных идёт мельче (обычно 1м),
		// а индикаторы, выходы стратегий, разметка точек входа и признаки модели
		// считаются на этом шаге. Напр. 5: 12 баров lookahead = 1 час горизонта —
		// как было в исходной 5-минутной настройке, но на данных, собранных каждую минуту.
		AnalysisIntervalMin: 5,
		// Названия стратегий системы для сбора их выходов совпадают с Names() набора
		// strategy.Set (defaultOrder) — см. internal/strategy/set.go.
		StrategyNames: []string{
			"композит", "пробой-ретест", "отскок-уровень", "ложный-пробой", "канал",
			"паттерны", "объёмы", "фибоначчи", "пивот", "отскок-тренд", "моментум",
		},
		Labeling: Labeling{
			// Цель 1% / просадка 0.5% (для шага анализа 5м, горизонт 12 баров = 1 час)
			// слишком строги: в спокойные дни (размах <1.5%, напр. SBER 18.09) не
			// находится НИ одной точки — движение ≥1% всегда прерывается откатом >0.5%.
			// 0.5%/0.25% дают валидные точки и в тихие дни, оставаясь выше издержек
			// круглой сделки (~0.3%). Параметры переопределяются через ai_config.json.
			// Свинг-разметка (pivot): покупаем в локальных минимумах, продаём в
			// локальных максимумах — много точек покупки/продажи, ловящих разницу
			// между свингами. MinProfitPct — минимальная отдача от локального
			// экстремума за горизонт lookahead_bars.
			Mode:           "pivot",
			MinProfitPct:   0.5,
			MaxDrawdownPct: 0.25,
			LookaheadBars:  12, // 12×5м = 1 час горизонта проверки
			LookbackBars:   60,
			PivotWindow:    2, // 2 бара: «свежий» минимум/максимум за это окно
			// MaxPointsPerDay: не более 10 покупок и 10 продаж за день на тикер, самых прибыльных.
			MaxPointsPerDay: 10,
			// MinPairProfitPct: отсекаем пары «купил→продал» с прибылью ниже 0.5% (по экстремам
			// Low/High) — они не приносят прибыли даже до издержек. Выше порога — размечаем.
			MinPairProfitPct: 0.5,
		},
		Model: ModelCfg{
			Algorithm: "gbm", // чистый Go-градиентный бустинг (см. model.go): LightGBM потребовал бы cgo
			// Окно обучения модели сделок — ДВА ГОДА (730 дней): больше разнообразных
			// размеченных примеров → модель реже переобучается под последнюю неделю и
			// лучше генерализует между режимами. Цена: больший объём данных в памяти и
			// дольше каждый дообучение (EOD-тренинг и backfill). Переопределяется флагом
			// --retrain-window-days или полем config.json `model.retrain_window_days`.
			RetrainWindowDays: 730,
			ValDays:           5,
			DecisionThreshold: 0.5, // порог решения: при безусловном 0.65 сигмоида почти никогда
			// не превышает его и модель молчала (валидация precision=0). 0.5 — более сбалансированно
			// для справочных сигналов: BUY, если P(buy)≥0.5 и ≥P(sell).
			ClassWeights: "auto",
			Trees:        250,
			Depth:        4,
			LearnRate:    0.1,
			Subsample:    0.9,
			// Живое дообучение нейросети прогноза графика по последним ДВУМ ГОДАМ (730 дней)
			// сырых данных: шире охват режимов/сезонов → стабильнее прогноз кривой. Цена — более
			// долгое фоновое переобучение после закрытия дня (а при старте — фоновый catchup).
			// Переопределяется флагом --forecast-retrain-days или полем config.json `model.forecast_retrain_days`.
			ForecastRetrainDays: 730,
			// Сверка «недотренированности» при старте: проверяем, за какой период raw дни
			// не размечены/не обучены, и фоном дообучаем нейросети (см. catchup.go).
			CatchUpOnStart:    true, // фоновое размечание+дообучение на старте
			CatchUpWindowDays: 90,   // на сколько календарных дней назад смотреть
		},
		Storage: StorageCfg{
			Format: "file", // файловое хранилище (TSV-строки) без внешних зависимостей
			Path:   "./ai_strategy_data",
		},
		Shape: ShapeCfg{
			Days:             45,   // сколько последних торговых дней формируют «типичный» рисунок дня
			MinDays:          5,    // минимум дней в профиле, иначе прогноз ненадёжен (fallback на нейросеть)
			WeekMinDays:      3,    // минимум дней конкретного дня недели для его профиля (иначе — общий)
			Smooth:           3,    // сглаживание профиля по бакетам времени (окно MA)
			MomentumStrength: 0.30, // сила дрейфа по текущему моментуму последних баров
			EMAStrength:      0.25, // сила наклона EMA10/EMA30 (живые индикаторы движения)
			TailDF:           4.0,  // толстые хвосты шума (Student-t)
			GarchLambda:      0.94, // память кластера волатильности
			VolScale:         1.0,  // масштаб шума относительно реализованной волатильности дня
			BiasStrength:     1.0,  // сила калиброванного внутридневного дрейфа из walk-forward самообучения
		},
		Reversal: ReversalCfg{
			// Реверс-фильтр «ИИ-прогноз» (см. reversal.go): ловит внутридневные развороты
			// тренда по реальным барам дня, дополняя (и при конфликте перекрывая) прогнозную
			// кривую, которая экстраполирует сложившийся тренд и не видит точку разворота.
			Enabled:       true,
			LookbackBars:  18,    // окно поиска недавнего движения (18×5м ≈ 1.5 часа)
			DeclinePct:    0.004, // мин. внутридневное падение/рост перед разворотом (0.4%)
			BouncePct:     0.001, // мин. отскок от экстремума, чтобы считать разворот начатым (0.1%)
			ChasePct:      0.012, // макс. отскок от экстремума — вход у дна, не гонка (1.2%)
			LowWindowBars: 8,     // экстремум должен быть не старше N баров (≈40 мин на 5м)
			MinReturnPct:  0.004, // мин. ожидаемая доходность сетапа к цели (0.4%)
			StopBufferPct: 0.002, // запас стопа за экстремум (0.2%)
			// Мин. число минимумов (падений) падающего ножа ПЕРЕД входом: НЕ покупаем на
			// первом падении, а ждём три минимума (тройную впадину) — там разворот устоит.
			MinMinima: 3,
		},
	}
}

// Config — конфигурация модуля (переносится в ai_strategy_data/config/config.json).
type Config struct {
	Timeframe           string      `json:"timeframe"`
	DataDir             string      `json:"data_dir"`
	AnalysisIntervalMin int         `json:"analysis_interval_min"` // бар анализа/разметки, мин (сбор идёт мельче: 1м)
	StrategyNames       []string    `json:"strategy_names"`        // имена стратегий, чьи выходы собирать
	Labeling            Labeling    `json:"labeling"`
	Model               ModelCfg    `json:"model"`
	Storage             StorageCfg  `json:"storage"`
	Shape               ShapeCfg    `json:"shape"`
	Reversal            ReversalCfg `json:"reversal"` // реверс-фильтр внутридневных разворотов
}

// ShapeCfg — параметры профиля «типичного» внутридневного движения акции (shape prior).
// Прогноз строится как остаток этого типичного пути от текущей точки (учёт прошлых
// дней/недель, общий вид поведения акции) + текущий моментум/наклон EMA + шум.
type ShapeCfg struct {
	Days             int     `json:"days"`              // сколько последних торговых дней формируют профиль
	MinDays          int     `json:"min_days"`          // минимум дней в профиле, иначе fallback
	WeekMinDays      int     `json:"week_min_days"`     // минимум дней дня недели для его профиля
	Smooth           int     `json:"smooth"`            // окно сглаживания профиля (MA по бакетам)
	MomentumStrength float64 `json:"momentum_strength"` // сила дрейфа по текущему моментуму
	EMAStrength      float64 `json:"ema_strength"`      // сила наклона EMA10/EMA30
	TailDF           float64 `json:"tail_df"`           // толстые хвосты шума (Student-t)
	GarchLambda      float64 `json:"garch_lambda"`      // память кластера волатильности
	VolScale         float64 `json:"vol_scale"`         // масштаб шума относительно реализованной волатильности дня
	// BiasStrength — сила применения калиброванного внутридневного дрейфа (walk-forward
	// самообучение, forecast_calib.json) к основному shape-графику: 0 — выключено.
	BiasStrength float64 `json:"bias_strength"`
}

// ReversalCfg — параметры реверс-фильтра стратегии «ИИ-прогноз» (reversal.go):
// live-детекция внутридневного разворота тренда по реальным барам дня, чтобы ловить
// отскоки, которые прогнозная кривая (экстраполяция тренда) не видит.
type ReversalCfg struct {
	Enabled       bool    `json:"enabled"`         // вкл/выкл фильтр
	LookbackBars  int     `json:"lookback_bars"`   // окно поиска недавнего движения (баров анализа)
	DeclinePct    float64 `json:"decline_pct"`     // мин. внутридневное падение/рост перед разворотом (доля)
	BouncePct     float64 `json:"bounce_pct"`      // мин. отскок от экстремума, разворот начался (доля)
	ChasePct      float64 `json:"chase_pct"`       // макс. отскок от экстремума — вход у дна (доля)
	LowWindowBars int     `json:"low_window_bars"` // экстремум не старше N баров (иначе повторное движение)
	MinReturnPct  float64 `json:"min_return_pct"`  // мин. ожидаемая доходность сетапа к цели (доля)
	StopBufferPct float64 `json:"stop_buffer_pct"` // запас стопа за экстремум (доля)
	MinMinima     int     `json:"min_minima"`      // мин. число нисходящих минимумов (падений ножа) ПЕРЕД входом
}

// Labeling — параметры пост-анализа и разметки целевых точек (Блок 2).
type Labeling struct {
	Mode           string  `json:"mode"`             // "clean" — детектор чистого хода (как было), "pivot" — свинг-разметка лоу/хай (много покупок/продаж)
	MinProfitPct   float64 `json:"min_profit_pct"`   // X% — целевое движение для точки покупки/продажи
	MaxDrawdownPct float64 `json:"max_drawdown_pct"` // Y% — допустимое промежуточное падение/рост (для режима clean)
	LookaheadBars  int     `json:"lookahead_bars"`   // N баров вперёд (горизонт проверки)
	LookbackBars   int     `json:"lookback_bars"`    // сколько истории нужно индикаторам
	PivotWindow    int     `json:"pivot_window"`     // режим pivot: полуширина окна локального экстремума (в барах)
	// MaxPointsPerDay — потолок размеченных точек ЗА ДЕНЬ на тикер: не более N покупок и
	// N продаж, из всех кандидатов дня оставляем самые прибыльные (по GainPct). Нужно, чтобы
	// датасет модели не раздувался лавиной однотипных точек и ИИ учился на ЛУЧШИХ входах/выходах.
	MaxPointsPerDay int `json:"max_points_per_day"`
	// MinPairProfitPct — мин. «чистая» прибыль ОДНОЙ пары «купил→продал» (%, от цены покупки),
	// чтобы отсечь микро/шумовые пары, не дающие прибыли даже до издержек (напр. пара +0.6%
	// у MTSS на почти плоском дне). Пары ниже порога в оптимальную цепочку НЕ попадают:
	// размечаем только сделки, реально приносящие прибыль. 0 — порог выключен.
	MinPairProfitPct float64 `json:"min_pair_profit_pct"`
}

// ModelCfg — параметры модели (Блок 3).
type ModelCfg struct {
	Algorithm         string  `json:"algorithm"`
	RetrainWindowDays int     `json:"retrain_window_days"`
	ValDays           int     `json:"val_days"`
	DecisionThreshold float64 `json:"decision_threshold"`
	ClassWeights      string  `json:"class_weights"`
	Trees             int     `json:"trees"`
	Depth             int     `json:"depth"`
	LearnRate         float64 `json:"learn_rate"`
	Subsample         float64 `json:"subsample"`
	// ForecastRetrainDays — окно (календарных дней) сырых данных, по которым живой
	// процесс переобучает нейросеть прогноза графика (forecast_net) после каждого
	// закрытия дня. ≤0 — вся накопленная история.
	ForecastRetrainDays int `json:"forecast_retrain_days"`
	// CatchUpOnStart — при старте проверить, за какой период нейросети недообучены
	// (есть сырые дни без размеченных/обученных точек), и фоном разметить + дообучить.
	CatchUpOnStart bool `json:"catch_up_on_start"`
	// CatchUpWindowDays — на сколько календарных дней назад смотреть при сверке старта.
	CatchUpWindowDays int `json:"catch_up_window_days"`
}

// StorageCfg — где и как хранятся сырые/размеченные данные и модели.
type StorageCfg struct {
	Format string `json:"format"` // "file" (TSV), допускается "sqlite" для расширения
	Path   string `json:"path"`
}

// BaseDir возвращает корень хранилища модуля.
func (c Config) BaseDir() string { return c.Storage.Path }

// Dir возвращает подкаталог хранилища (raw/labeled/models/reports), создавая его.
func (c Config) Dir(name string) (string, error) {
	p := filepath.Join(c.BaseDir(), name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", err
	}
	return p, nil
}

// Load загружает конфигурацию из файла; при отсутствии файла возвращает DefaultConfig
// (и может сохранить её, если cfgPath задан корректно). Необязательный путь.
func Load(cfgPath string) (Config, error) {
	cfg := DefaultConfig()
	if cfgPath == "" {
		return cfg, nil
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Первый запуск: сохраняем дефолты на диск для ручной правки.
			_ = os.MkdirAll(filepath.Dir(cfgPath), 0o755)
			if jb, jerr := json.MarshalIndent(cfg, "", "  "); jerr == nil {
				_ = os.WriteFile(cfgPath, jb, 0o644)
			}
			return cfg, nil
		}
		return cfg, fmt.Errorf("aistrat: прочитать конфиг %s: %w", cfgPath, err)
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("aistrat: разобрать конфиг %s: %w", cfgPath, err)
	}
	return cfg, nil
}
