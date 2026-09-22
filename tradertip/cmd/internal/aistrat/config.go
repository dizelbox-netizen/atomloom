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
		},
		Model: ModelCfg{
			Algorithm:         "gbm", // чистый Go-градиентный бустинг (см. model.go): LightGBM потребовал бы cgo
			RetrainWindowDays: 30,
			ValDays:           5,
			DecisionThreshold: 0.5, // порог решения: при безусловном 0.65 сигмоида почти никогда
			// не превышает его и модель молчала (валидация precision=0). 0.5 — более сбалансированно
			// для справочных сигналов: BUY, если P(buy)≥0.5 и ≥P(sell).
			ClassWeights: "auto",
			Trees:        250,
			Depth:        4,
			LearnRate:    0.1,
			Subsample:    0.9,
		},
		Storage: StorageCfg{
			Format: "file", // файловое хранилище (TSV-строки) без внешних зависимостей
			Path:   "./ai_strategy_data",
		},
	}
}

// Config — конфигурация модуля (переносится в ai_strategy_data/config/config.json).
type Config struct {
	Timeframe           string     `json:"timeframe"`
	DataDir             string     `json:"data_dir"`
	AnalysisIntervalMin int        `json:"analysis_interval_min"` // бар анализа/разметки, мин (сбор идёт мельче: 1м)
	StrategyNames       []string   `json:"strategy_names"`        // имена стратегий, чьи выходы собирать
	Labeling            Labeling   `json:"labeling"`
	Model               ModelCfg   `json:"model"`
	Storage             StorageCfg `json:"storage"`
}

// Labeling — параметры пост-анализа и разметки целевых точек (Блок 2).
type Labeling struct {
	Mode           string  `json:"mode"`             // "clean" — детектор чистого хода (как было), "pivot" — свинг-разметка лоу/хай (много покупок/продаж)
	MinProfitPct   float64 `json:"min_profit_pct"`   // X% — целевое движение для точки покупки/продажи
	MaxDrawdownPct float64 `json:"max_drawdown_pct"` // Y% — допустимое промежуточное падение/рост (для режима clean)
	LookaheadBars  int     `json:"lookahead_bars"`   // N баров вперёд (горизонт проверки)
	LookbackBars   int     `json:"lookback_bars"`    // сколько истории нужно индикаторам
	PivotWindow    int     `json:"pivot_window"`     // режим pivot: полуширина окна локального экстремума (в барах)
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
