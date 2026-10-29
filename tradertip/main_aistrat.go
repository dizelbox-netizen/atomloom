package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// aiProgSignal возвращает провайдера 13-й стратегии «ИИ-прогноз» для набора движка: по
// тикеру отдаёт Result из aistrat.ForecastTradePlan (BUY/SELL по прибыльной кругосветке
// на прогнозной кривой остатка дня), чтобы сигнал влиял на композитный балл и набор.
// Без прибыльного сетапа на прогнозе — Hold без сигнала.
//
// Если подключён буфер заявок ИИ-прогноза (forecastBuffer, автоторговля): сначала
// спрашиваем его — когда «время входа по прогнозу» наступило, предлагаем отложенную
// заявку как 13-ю стратегию (дальше движок гонит её через ВСЕ обычные гейты входа).
// Иначе берём обычный живой прогноз.
func aiProgSignal(ai *aistrat.AIStrategy, buf *forecastBuffer) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		if buf != nil {
			if sig, sc, det, ok := buf.offerEntry(ticker, time.Now()); ok {
				s := strategy.Hold
				score := 0.0
				switch sig {
				case "BUY":
					s, score = strategy.Buy, sc
				case "SELL":
					s, score = strategy.Sell, -sc
				}
				if s != strategy.Hold {
					return strategy.Result{Name: strategy.AIProgName, Signal: s, Score: score, Fired: true, Detail: det}
				}
			}
		}
		plan := ai.ForecastTradePlan(time.Now(), ticker)
		sig := strategy.Hold
		score := 0.0
		fired := false
		var det string
		if plan != nil {
			switch plan.Signal {
			case "BUY":
				sig, score, fired = strategy.Buy, plan.Score, true
			case "SELL":
				sig, score, fired = strategy.Sell, -plan.Score, true
			}
			if fired {
				det = plan.Reason
			}
		}
		return strategy.Result{Name: strategy.AIProgName, Signal: sig, Score: score, Fired: fired, Detail: det}
	}
}

// aiStrategySignal возвращает провайдера 12-й стратегии «ИИ-модуль» для набора движка:
// по тикеру отдаёт Result рекомендации обученной ИИ-модели (BUY → +уверенность,
// SELL → −уверенность), чтобы её сигнал влиял на композитный балл и строку [стратегии].
// Пока модель не обучена (нет сделок/данных) — результат Hold без сигнала (не мешает).
func aiStrategySignal(ai *aistrat.AIStrategy) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		r := ai.RecommendationByTicker(ticker)
		sig := strategy.Hold
		var score float64
		fired := false
		if r != nil && r.Trained {
			switch r.Action {
			case "BUY":
				sig, score, fired = strategy.Buy, r.Confidence, true
			case "SELL":
				sig, score, fired = strategy.Sell, -r.Confidence, true
			}
			if fired {
				return strategy.Result{Name: strategy.AIStrategyName, Signal: sig, Score: score, Fired: true,
					Detail: fmt.Sprintf("ИИ-модуль: %s (увер. %.0f%%)", r.Action, r.Confidence*100)}
			}
		}
		return strategy.Result{Name: strategy.AIStrategyName, Signal: sig, Score: score, Fired: fired}
	}
}

// main_aistrat.go — интеграция ИИ-модуля (Блоки 4/5/6) в основной процесс.
//
// ИИ-стратегия живёт независимым фоновым циклом поверх общего источника свечей
// (CandleSource), не вторгаясь во внутренности движка: движок торгует своим
// композитом, а ИИ-модуль рядом собирает данные, предсказывает и учится.
// Такая изоляция соответствует ТЗ (Блок 1 — автономный сбор данных) и не
// рискует сломать существующий конвейер заявок.
//
// Цикл:
//   - каждые refresh секунд — fetch свечей баров по каждому тикеру рабочего списка
//     за окно (нужно ≥60 баров для индикаторов), отдать в ai.ProcessCandles:
//     запись бара (Блок 1) + реально-временная рекомендация (Блок 5);
//   - после закрытия вечерней сессии (23:10 МСК) — ai.CloseDay(сегодня):
//     финализация записи, разметка дня (Блок 2), дообучение модели (Блок 3).

// needAIAnalysisBars — сколько последних АНАЛИЗ-баров на тикер держим для
// индикаторов/прогноза (индикаторам нужно ≥60; берём 90 с запасом).
const needAIAnalysisBars = 90

// runAI запускает фоновый цикл ИИ-модуля до отмены ctx.
func runAI(ctx context.Context, src CandleSource, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration) {
	// Сбор идёт мельче (1м), но индикаторы/прогноз — на шаге ананаза cfg.AnalysisIntervalMin.
	// Окно загрузки 1-м свечей должно покрыть ≥60 анализ-баров, но оставаться в рамках
	// одного запроса MOEX (≤500 свечей): берём needAIAnalysisBars×анализ-шаг.
	anMin := ai.Config().AnalysisIntervalMin
	needBars := needAIAnalysisBars * anMin // 1-м свечей на тикер за опрос
	if needBars > 490 {
		needBars = 490
	}
	log.Printf("[ai-strategy] цикл: %d тикеров, сбор=%dм, анализ=%dм, окно=%d 1-м баров, интервал=%s",
		len(stocks), interval, anMin, needBars, refresh)

	var closedToday string // дата, за которую уже отработал CloseDay (формат YYYY-MM-DD)
	var recDay string      // МСК-день, на который открыта запись ИИ-модуля

	tick := time.NewTicker(refresh)
	defer tick.Stop()
	for {
		now := time.Now()

		// Переоткрытие дня в долгоживущем процессе: CloseDay (после 23:10 МСК) гасит
		// запись сырых баров, а Open() вызывается только при старте — на следующий день
		// сбор данных не возобновлялся, и график «Рынок · подготовка заявок» показывал
		// вчерашний день (DayBars за сегодня пуст). Смена МСК-даты (файлы дня живут по
		// МСК) — сигнал переоткрыть запись; ReopenDay сам выйдет, если день ещё открыт.
		// В выходные запись просто не получит баров и безвредна.
		if mskDay := now.In(risk.MSK).Format("2006-01-02"); mskDay != recDay {
			recDay = mskDay
			ai.ReopenDay()
		}

		pollOnce(ctx, src, stocks, ai, interval, needBars, now)

		// Закрытие дня после конца вечерней сессии (23:10 МСК): размечаем прошедший
		// торговый день и дообучаем модель на скользящем окне.
		day := now.Format("2006-01-02")
		if (now.Hour() > 23 || (now.Hour() == 23 && now.Minute() >= 10)) && closedToday != day {
			closedToday = day
			go ai.CloseDay(now) // в фоне: разметка+обучение могут занять секунды
		}

		select {
		case <-ctx.Done():
			log.Printf("[ai-strategy] остановка цикла")
			ai.CloseDay(now) // финализируем текущий день при выходе
			return
		case <-tick.C:
		}
	}
}

// pollOnce обновляет бары и рекомендации по всем тикерам за один проход.
func pollOnce(ctx context.Context, src CandleSource, stocks []Stock, ai *aistrat.AIStrategy, interval, needBars int, now time.Time) {
	// Окно: needBars последних 1-м свечей по тикеру + запас на хвост предыдущей
	// сессии. Индикаторам (makeRecords/ComputeIndicators) нужно ≥60 анализ-баров,
	// а это ~5 часов внутридневной истории: в начале-середине дня их в текущем окне
	// нет, и таблица рекомендаций пустует («Фоновый цикл ещё не собрал данные»),
	// хотя данные пишутся. Добавляем 24ч назад — хвост прошедшей сессии добирает
	// анализ-бары уже с первой минуты торгов (MOEX сам пагинирует диапазоны >500 свечей).
	from := now.Add(-time.Duration(needBars*interval+1440) * time.Minute)
	for _, s := range stocks {
		if ctx.Err() != nil {
			return
		}
		mc, err := src.Candles(ctx, s.Ticker, interval, from, now)
		if err != nil || len(mc) == 0 {
			continue // пропускаем тикер при сбое источника — не валим весь цикл (Блок 6)
		}
		bars := make([]aistrat.Bar, 0, len(mc))
		for _, c := range mc {
			bars = append(bars, aistrat.Bar{
				Time: c.Begin, Open: c.Open, High: c.High,
				Low: c.Low, Close: c.Close, Volume: float64(c.Volume),
			})
		}
		ai.ProcessCandles(s.Ticker, bars)
	}
}
