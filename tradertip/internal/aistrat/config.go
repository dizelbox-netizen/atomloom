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
	"os"
	"path/filepath"
	"slices"
)

// DefaultConfig возвращает конфигурацию модуля со значениями по умолчанию из ТЗ.
func DefaultConfig() Config {
	return Config{
		CatchUpWork:  DefaultWorkLimits(),
		Finalization: FinalizationPolicy{Mode: "previous_civil_day"},
		Timeframe:    "5m",
		DataDir:      "./ai_strategy_data",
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
			// для справочных сигналов: BUY, если P(buy)≥0.5, ≥P(sell) и отрыв от hold ≥ margin.
			// DecisionMargin — отрыв от hold (0.10): слабые сигналы «чуть увереннее hold»
			// гасятся в HOLD, вместо бинарных BUY/SELL «либо 1, либо 0» (T320, 29.10.2026).
			DecisionMargin: 0.10,
			ClassWeights:   "auto",
			Trees:          250,
			Depth:          4,
			LearnRate:      0.1,
			Subsample:      0.9,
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
			Days:        45, // сколько последних торговых дней формируют «типичный» рисунок дня
			MinDays:     5,  // минимум дней в профиле, иначе прогноз ненадёжен (fallback на нейросеть)
			WeekMinDays: 3,  // минимум дней конкретного дня недели для его профиля (иначе — общий)
			Smooth:      3,  // сглаживание профиля по бакетам времени (окно MA)
			// Продолжение текущего хода на глубину прогноза (масштабируется по горизонту,
			// см. shapeForecast). 0 — выключено: walk-forward свип на 5м данных росс.
			// рынка показал, что внутридневное продолжение НЕ даёт прироста точности
			// (реверс сильнее продолжения; свип mom 0.05..0.3 — RMSE монотонно хуже).
			MomentumStrength: 0.0,  // сила дрейфа по текущему моментуму последних баров
			EMAStrength:      0.0,  // сила наклона EMA10/EMA30 (живые индикаторы движения)
			TailDF:           4.0,  // legacy JSON: не влияет на центральную линию
			GarchLambda:      0.94, // legacy JSON: не влияет на центральную линию
			VolScale:         1.0,  // legacy JSON: не влияет на центральную линию
			BiasStrength:     1.0,  // сила калиброванного внутридневного дрейфа из walk-forward самообучения
			// Тюнинг walk-forward --shape-eval (01.10, OOS 14/30/60 дней × 112 тикеров):
			// аналоговые дни kNN — главный источник сигнала (dir 0.51→0.53-0.54);
			// амплитуда профиля по оптимуму оценки (0.17, skill@opt +0.002 — прогноз
			// чуть точнее базы «флэт»); моментум/EMA-продолжение на 5м российском
			// рынке прироста НЕ даёт (внутридневной реверс сильнее продолжения —
			// свип 0.05..0.3 ухудшал skill), реверсы ловит reversal-фильтр.
			// Если история собрана заново — прогнать --shape-eval и обновить
			// амплитуду/аналоги по свежему отчёту.
			RecencyHalflife: 60,       // полураспад веса дня истории, торговых дней (0 — все дни равны)
			OutlierMult:     3.0,      // выбросной день: волатильность > mult×медианы окна — не в профиль (0 — выкл)
			AnalogK:         30,       // k аналоговых дней для условного профиля (0 — чистый безусловный профиль)
			AnalogWeight:    0.9,      // вес аналогового остатка дня против профильного [0..1]
			AnalogMode:      "median", // медиана аналогов + конус 15/85% (см. AnalogMode)
			AnalogState:     true,     // kNN по вектору состояния (признаки → прогноз, как у ИИ2)
			// Амплитуда пути: компромисс РЕАЛИЗМ/точность (решение 02.10.2026). RMSE-оптимум
			// оценки --shape-eval ≈ 0.01 (линия-флэт), но плоская линия «не отображает
			// реальность» — реальный день (SBER 02.10: ход 1.33%) против линии 0.19%.
			// 0.6 даёт размах линии ≈ 60% типичного хода аналогов ценой skill −0.017
			// против −0.007 (обе ≈ 0 — сигнала ни там, ни там нет); неопределённость
			// несёт конус 10/90% (покрытие 70%). 0 — полная.
			Amplitude: 0.6,
			// Амплитуда по куска́м горизонта [≤60м, ≤120м, ≤240м, дальше]: ровно амплитуда
			// оптимума по всему горизонту (отчёт --shape-eval). Пусто/нулевые — Amplitude.
			AmpByH: []float64{0.6, 0.6, 0.6, 0.6},
			// Legacy JSON: сохранён для совместимости настроек. Искусственная текстура
			// исключена из центрального пути и торгового плана при любом значении.
			NoiseScale: 0.35,
			// Многогоризонтный путь ПО ВЕКТОРУ ПРИЗНАКОВ (подход ИИ2-ансамбля,
			// pathvec.go; 02.10.2026 — основной путь жёлтого «ИИ-прогноза»): по каждому
			// горизонту {6,12,24,48,96,144} анализ-баров обучается ridge-медиана будущей
			// лог-доходности от вектора состояния; путь — кусочно-линейный через
			// предсказания узлов + конус 10/90% отложенных остатков. Мало
			// истории/нет вектора — фолбэк на профиль «типичного» дня и аналоги.
			PathEnabled: true,
			// Калибровка РАЗМАХА пути по «типичному похожему дню» (медиана размахов
			// отдельных аналогов): медиана путей сжимает ход в ~2 раза против
			// реального дня — линия масштабируется к реалистичному размаху (фактор ≤3).
			PathSwing: true,
			// Вол-нормализация аналогов (03.10.2026): остатки дней-кандидатов приводятся
			// к сегодняшней воле — пики/низы прогноза соответствуют ТЕКУЩЕМУ режиму
			// бумаги, а не воле случайного дня из истории.
			AnalogVolNorm: true,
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
		// Гейт «покупка только у минимума» (решение 12.10.2026 по инциденту CHMF:
		// вход 12:26 при минимуме 11:56 — модель рекомендовала покупку, когда цена
		// уже ушла от недавнего дна; обучение и рекомендации должны учитывать, ГДЕ
		// сейчас цена относительно предыдущего минимума). Признаки положения цены
		// (RangePos/MinDistPct/MaxDistPct) уходят в модель, а гейт жёстко гасит
		// рекомендацию, если цена не у экстремума.
		MinGate: MinGateCfg{
			Enabled:        true,
			WindowBars:     12,   // окно поиска минимума/максимума: 12×5м = 1 час
			MaxAboveMinPct: 0.3,  // макс. удаление закрытия от минимума окна, % (0.3% ≈ издержки круга)
			MaxRangePos:    0.5,  // макс. положение закрытия в диапазоне окна (0.5 = верхняя половина запрещена)
			SellMirror:     true, // зеркально для SELL: продавать только у максимума окна
		},
	}
}

// Config — конфигурация модуля (переносится в ai_strategy_data/config/config.json).
type Config struct {
	Finalization        FinalizationPolicy `json:"finalization"`
	CatchUpWork         WorkLimits         `json:"catch_up_work"`
	Timeframe           string             `json:"timeframe"`
	DataDir             string             `json:"data_dir"`
	AnalysisIntervalMin int                `json:"analysis_interval_min"` // бар анализа/разметки, мин (сбор идёт мельче: 1м)
	StrategyNames       []string           `json:"strategy_names"`        // имена стратегий, чьи выходы собирать
	Labeling            Labeling           `json:"labeling"`
	Model               ModelCfg           `json:"model"`
	Storage             StorageCfg         `json:"storage"`
	Shape               ShapeCfg           `json:"shape"`
	Reversal            ReversalCfg        `json:"reversal"` // реверс-фильтр внутридневных разворотов
	MinGate             MinGateCfg         `json:"min_gate"` // гейт «покупка только у минимума»
}

// Clone keeps callers and HTTP configuration views from changing the feature
// order or forecast parameters held by a running research strategy.
func (c Config) Clone() Config {
	c.StrategyNames = slices.Clone(c.StrategyNames)
	c.Shape.AmpByH = slices.Clone(c.Shape.AmpByH)
	c.Shape.PathHorizons = slices.Clone(c.Shape.PathHorizons)
	return c
}

// MinGateCfg — гейт «покупка только у минимума» (и зеркально «продажа только у
// максимума»): рекомендация BUY гасится в HOLD, если закрытие последнего бара
// анализа УШЛО от минимума последних WindowBars баров (цена «на пике от предыдущего
// минимума» — покупка вершины отскока, а не вход в дно; CHMF 12.10.2026: вход 12:26
// при минимуме 11:56). Те же величины уходят в модель признаками.
type MinGateCfg struct {
	Enabled bool `json:"enabled"`
	// WindowBars — окно поиска минимума/максимума в барах анализа (5м): 12 ≈ 1 час.
	WindowBars int `json:"window_bars"`
	// MaxAboveMinPct — макс. допустимое превышение закрытия над минимумом окна (или
	// отставание от максимума — для SELL), % от цены. 0 — проверка расстояния выключена.
	MaxAboveMinPct float64 `json:"max_above_min_pct"`
	// MaxRangePos — макс. положение закрытия в диапазоне окна [0..1]: 0.5 запрещает
	// покупку в верхней половине диапазона. 1 — проверка положения выключена.
	MaxRangePos float64 `json:"max_range_pos"`
	// SellMirror — применять зеркальное правило к SELL (продавать только у максимума).
	SellMirror bool `json:"sell_mirror"`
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
	// Legacy texture fields remain readable and captured, but do not affect
	// central forecasts, measured bands or trade plans.
	TailDF      float64 `json:"tail_df"`
	GarchLambda float64 `json:"garch_lambda"`
	VolScale    float64 `json:"vol_scale"`
	// BiasStrength — сила применения калиброванного внутридневного дрейфа (walk-forward
	// самообучение, forecast_calib.json) к основному shape-графику: 0 — выключено.
	BiasStrength float64 `json:"bias_strength"`
	// RecencyHalflife — полураспад веса дня истории при построении профиля (в торговых
	// днях): вчерашний режим рынка весит больше, чем двухмесячной давности. 0 — все дни
	// окна равнозначны (прежнее поведение).
	RecencyHalflife float64 `json:"recency_halflife"`
	// OutlierMult — робастность профиля: день, чья реализованная волатильность превышает
	// mult×медианы по окну (гэп, отчётный скачок, сбой данных), исключается из профиля,
	// иначе один такой день перекашивает средний «типичный» путь. 0 — без фильтра.
	OutlierMult float64 `json:"outlier_mult"`
	// AnalogK — число аналоговых дней (kNN) для условного профиля: утро сегодняшнего дня
	// сравнивается с утрами истории, и остаток дня берётся у k самых похожих дней, а не
	// у среднего всех дней. Прогноз наследует динамику «таких же» дней. 0 — выкл.
	AnalogK int `json:"analog_k"`
	// AnalogWeight — вес аналогового остатка дня в смеси с безусловным профильным
	// (0 — только профиль, 1 — только аналоги).
	AnalogWeight float64 `json:"analog_weight"`
	// AnalogMode — агрегация аналоговых дней: "median" — медиана распределения
	// «похожих дней» (робастна к выбросным дням; дефолт) + квантильный конус 10/90%
	// для полосы вокруг прогноза (покрытие 70% по walk-forward оценке); "mean" — прежнее взвешенное среднее без конуса.
	AnalogMode string `json:"analog_mode"`
	// AnalogState — kNN по ВЕКТОРУ СОСТОЯНИЯ (подход питоновских ансамблей): у текущего
	// момента собирается вектор признаков (возвраты на горизонтах в единицах воли,
	// воля + соотношение горизонтов, наклоны EMA8/32, RSI14, положение в дне, время),
	// и ищутся k ближайших состояний ИСТОРИИ (все дни × бакеты), а не только дни с
	// похожей формой утра. Остаток дня берётся у k ближайших состояний. false —
	// прежний сбор (форма последних analogWindowBars баров, якорь в том же бакете).
	AnalogState bool `json:"analog_state"`
	// Amplitude scales the profile component only. Momentum, EMA and calibration
	// stay independent; active AmpByH slots override this global value. Zero
	// preserves legacy full amplitude. Research grid fits are not OOS approval.
	Amplitude float64 `json:"shape_amplitude"`
	// AmpByH overrides [<=60m, <=120m, <=240m, tail]. Missing/nonpositive slots
	// use Amplitude. A missing list entry must never panic.
	AmpByH []float64 `json:"amp_by_h,omitempty"`
	// NoiseScale is a legacy, inactive texture field. It never creates a price
	// movement or changes the measured bands of the central forecast.
	NoiseScale float64 `json:"noise_scale"`
	// PathEnabled — многогоризонтный путь ПО ВЕКТОРУ ПРИЗНАКОВ (подход питоновского
	// ансамбля ИИ2, pathvec.go): в текущей точке собирается вектор состояния, по каждому
	// горизонту {6,12,24,48,96,144} бакетов обучается ridge-медиана будущей лог-доходности,
	// путь — через предсказания узлов и конус 10/90% отложенных остатков, без шума.
	// Качественно реалистичнее профиля «типичного» дня: линия отражает прогноз хода
	// конкретного дня, а не средний рисунок истории. false — прежний путь (профиль+аналоги).
	PathEnabled bool `json:"path_enabled"`
	// PathSwing — калибровка размаха пути по медианному размаху «похожих дней»:
	// медиана путей аналогов сжимает ход ~2× против реального дня (усреднение гасит
	// индивидуальные размахи), узлы масштабируются к реалистичному размаху (≤3×).
	PathSwing bool `json:"path_swing"`
	// AnalogVolNorm — вол-нормализация аналогов: остаток пути дня-кандидата
	// масштабируется к сегодняшней реализованной воле (baseVol/candVol, кламп
	// [0.5..2]) — иначе у спокойного дня аналоги «шумных» дней завышают пики/низы
	// прогноза. false — прежнее поведение (A/B через --ai-config).
	AnalogVolNorm bool `json:"analog_vol_norm"`
	// PathHorizons — горизонты узлов в бакетах анализа (пусто — {6,12,24,48,96}:
	// на 5м шаге 30м/1ч/2ч/4ч/8ч, зеркало PATH_HORIZONS у ИИ2).
	PathHorizons []int `json:"path_horizons,omitempty"`
	// PathLambda — L2-штраф ridge в нормировке ковариации (XᵀX/n + λI; 0 — дефолт
	// 0.05): регуляризация короткой истории тикера против подгонки шума.
	PathLambda float64 `json:"path_lambda,omitempty"`
	// PathAmp — амплитуда предсказаний узлов (0/1 — полная, как у ИИ2; <1 сжимает
	// прогнозный ход к факту в режиме точности).
	PathAmp float64 `json:"path_amplitude,omitempty"`
	// PathValFrac — доля ХВОСТА дней окна для OOS-остатков конуса (0 — 0.15).
	PathValFrac float64 `json:"path_val_frac,omitempty"`
	// PathMaxRows — потолок строк обучения на горизонт (прореживание по stride;
	// 0 — 6000, зеркало max_rows у PathQuantiles).
	PathMaxRows int `json:"path_max_rows,omitempty"`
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
	NoBuyRoundTripPct float64 `json:"no_buy_round_trip_pct"` // negative labels: estimated round-trip costs, default 0.3%
	Mode              string  `json:"mode"`                  // "clean" — детектор чистого хода (как было), "pivot" — свинг-разметка лоу/хай (много покупок/продаж)
	MinProfitPct      float64 `json:"min_profit_pct"`        // X% — целевое движение для точки покупки/продажи
	MaxDrawdownPct    float64 `json:"max_drawdown_pct"`      // Y% — допустимое промежуточное падение/рост (для режима clean)
	LookaheadBars     int     `json:"lookahead_bars"`        // N баров вперёд (горизонт проверки)
	LookbackBars      int     `json:"lookback_bars"`         // сколько истории нужно индикаторам
	PivotWindow       int     `json:"pivot_window"`          // режим pivot: полуширина окна локального экстремума (в барах)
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
	// DecisionMargin — минимальный отрыв вероятности ведущего класса от hold (п.п.,
	// например 0.10 = +10 п.п. против HOLD). Пересмотр 29.10.2026 (T320): сигнал
	// «увереннее hold лишь на волосок» гасится в HOLD, а не проходит по порогу 0.5 —
	// уменьшает бинарные BUY/SELL на слабых сетапах. 0 — гейт выключен.
	DecisionMargin float64 `json:"decision_margin"`
	ClassWeights   string  `json:"class_weights"`
	Trees          int     `json:"trees"`
	Depth          int     `json:"depth"`
	LearnRate      float64 `json:"learn_rate"`
	Subsample      float64 `json:"subsample"`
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
// labeled and models/model.json are the legacy layout after training-store
// migration. Use LoadDatasetFromDisk/ModelArtifactPath or snapshot export for
// the authoritative recommendation-model data. Forecast files stay in models.
func (c Config) Dir(name string) (string, error) {
	p := filepath.Join(c.BaseDir(), name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", err
	}
	return p, nil
}

// Load is a read-only compatibility wrapper. Empty path selects builtins;
// an explicit missing/invalid file returns no usable configuration. Defaults
// are created only by the separate, explicit aiconfig offline command.
func Load(cfgPath string) (Config, error) {
	cfg, _, err := ReadConfigSource(cfgPath)
	return cfg, err
}
