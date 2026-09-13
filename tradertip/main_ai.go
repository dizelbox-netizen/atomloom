package main

import (
	"context"
	"log"
	"sort"
	"time"

	"tradertip/internal/ai"
	"tradertip/internal/moex"
)

// Файл main_ai.go — интеграция Торгового ИИ-Модуля: сбор рыночных снимков,
// post-market разметка, ежедневное обучение и обратная связь по рекомендациям.

// toAICandles конвертирует канонические свечи источника в формат ИИ-модуля.
func toAICandles(src []moex.Candle) []ai.Candle {
	out := make([]ai.Candle, 0, len(src))
	for _, c := range src {
		out = append(out, ai.Candle{
			Open: c.Open, High: c.High, Low: c.Low,
			Close: c.Close, Volume: float64(c.Volume), Begin: c.Begin,
		})
	}
	return out
}

// aiTickers возвращает рабочий список модуля: из ai-конфига, либо все бумаги.
func aiTickers(stocks []Stock, svc *ai.Service) []string {
	if cfg := svc.Config(); len(cfg.Tickers) > 0 {
		return cfg.Tickers
	}
	out := make([]string, 0, len(stocks))
	for _, s := range stocks {
		out = append(out, s.Ticker)
	}
	return out
}

// aiHistoryDays оценивает, сколько календарных дней нужно запросить, чтобы после
// фильтрации завершенных баров осталось достаточно feature_window свечей. Для дневных
// свечей один календарный день соответствует одному бару, для внутридневных — считаем
// по рабочему окну ~12 часов и добавляем запас на выходные/пропуски.
func aiHistoryDays(cfg ai.Config) int {
	if cfg.FeatureWindow <= 0 {
		cfg.FeatureWindow = 60
	}
	needDays := cfg.FeatureWindow
	if cfg.CandleInterval < 1440 {
		minutes := cfg.FeatureWindow * cfg.CandleInterval
		needDays = (minutes + 12*60 - 1) / (12 * 60)
	} else {
		// На дневных свечах один бар = один торговый день, поэтому weekend и
		// праздники требуют примерно +2 календарных дня на каждые 5 торговых дней.
		needDays += needDays / 5 * 2
	}
	historyDays := needDays + 2
	if historyDays < 3 {
		historyDays = 3
	}
	return historyDays
}

// aiRefreshOnce запрашивает свежие свечи, строит признаки и обновляет модуль.
func aiRefreshOnce(ctx context.Context, src CandleSource, stocks []Stock, svc *ai.Service,
	interval int, halfSpread float64) {
	cfg := svc.Config()
	// История должна покрывать feature window с запасом. На дневных свечах 1 день
	// дает 1 бар; на внутридневных нельзя делить на 24 часа, потому что MOEX торгует
	// не круглые сутки (пример: 60-минутные бары ~13 в день). aiHistoryDays учитывает
	// торговое окно и поэтому не “экономит” историю на часовом интервале.
	historyDays := aiHistoryDays(cfg)
	from := historyFrom(time.Now(), cfg.CandleInterval, historyDays)
	for _, ticker := range aiTickers(stocks, svc) {
		select {
		case <-ctx.Done():
			return
		default:
		}
		candles, err := src.Candles(ctx, ticker, cfg.CandleInterval, from, time.Now())
		if err != nil || len(candles) == 0 {
			log.Printf("[ai] свечи %s: %v", ticker, err)
			continue
		}
		conv := toAICandles(completedCandles(candles, cfg.CandleInterval, time.Now()))
		// В живом цикле достаточно свежего хвоста: полная история может прийти
		// в backfill. Это снижает O(n²) пересчёта признаков при каждом опросе.
		tail := cfg.FeatureWindow * 2
		if tail < cfg.FeatureWindow+1 {
			tail = cfg.FeatureWindow + 1
		}
		if len(conv) > tail {
			conv = conv[len(conv)-tail:]
		}
		snaps := make([]ai.Snapshot, 0, len(conv))
		lookback := cfg.FeatureWindow * 2
		if lookback < 80 {
			lookback = 80
		}
		for i := range conv {
			start := 0
			if i > lookback {
				start = i - lookback
			}
			snaps = append(snaps, ai.SnapshotFromCandles(ticker, conv[start:i+1], cfg.CandleInterval, halfSpread))
		}
		if _, err := svc.ObserveBatch(snaps, time.Now()); err != nil {
			log.Printf("[ai] снимки %s: %v", ticker, err)
		}
	}
}

// completedCandles оставляет только завершённые свечи: если биржа отдаёт текущий
// формирующийся бар, его High/Low/Close ещё изменятся и их нельзя ни сохранять как
// «снимок истории», ни использовать для post-market разметки.
func completedCandles(src []moex.Candle, intervalMinutes int, now time.Time) []moex.Candle {
	if intervalMinutes <= 0 {
		intervalMinutes = 1
	}
	out := make([]moex.Candle, 0, len(src))
	for _, c := range src {
		if c.Begin.IsZero() {
			continue
		}
		if c.Begin.Add(time.Duration(intervalMinutes) * time.Minute).After(now) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Begin.Before(out[j].Begin) })
	return out
}

func moscowLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return time.FixedZone("MSK", 3*60*60)
	}
	return loc
}

// aiCompletedTradingDay возвращает последний день, для которого hindsight-горизонт
// уже закрыт. Функция нужна, чтобы после полуночи не ждать следующий вечер.
func aiCompletedTradingDay(cfg ai.Config, now time.Time) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, moscowLocation())
	readyAt := today.Add(22*60*time.Minute + 45*time.Minute +
		time.Duration(cfg.FutureWindow*cfg.CandleInterval)*time.Minute + 5*time.Minute)
	if now.Before(readyAt) {
		return today.AddDate(0, 0, -1)
	}
	return today
}

// aiDailyJob размечает завершившийся торговый день и запускает обучение.
// Пост-маркет джоба начинается только после 22:45 + future horizon, иначе последние
// intraday-сделки не имели полного hindsight-окна. Дополнительно обрабатываем
// предыдущий календарный день — полезно после рестарта/простоя.
func aiDailyJob(ctx context.Context, svc *ai.Service, force bool) (bool, time.Time) {
	cfg := svc.Config()
	now := time.Now().In(moscowLocation())
	horizon := time.Duration(cfg.FutureWindow*cfg.CandleInterval) * time.Minute

	// Определяем последний ЗАВЕРШЕННЫЙ торговый день, а не текущую календарную дату.
	// Иначе после полуночи ждали бы новый день до 23:20 и теряли сутки на обучении.
	completedDay := aiCompletedTradingDay(cfg, now)
	completedClose := completedDay.Add(22*60*time.Minute + 45*time.Minute)
	readyAt := completedClose.Add(horizon + 5*time.Minute)
	if !force && now.Before(readyAt) {
		return false, time.Time{}
	}

	// Модель уже обучалась после завершения торгового дня: не переразмечаем и не
	// переобучаем модель заново на каждом рестарте. Иначе старта дашборда ждал бы
	// весь цикл post-market, хотя веса уже лежат на диске.
	if !force && svc.TrainedAt().After(completedClose) {
		return false, time.Time{}
	}

	// Текущий и предыдущий день: первый — основной, второй закрывает пропуск после
	// рестарта. LabelSnapshots все равно не размечает частичные горизонты.
	days := []time.Time{
		time.Date(completedDay.Year(), completedDay.Month(), completedDay.Day(), 0, 0, 0, 0, time.UTC),
		time.Date(completedDay.Year(), completedDay.Month(), completedDay.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1),
	}
	labeled := 0
	for _, day := range days {
		n, err := svc.LabelDay(day)
		if err != nil {
			log.Printf("[ai] разметка %s: %v", day.Format("2006-01-02"), err)
			return false, time.Time{}
		}
		labeled += n
	}
	if labeled == 0 && !force {
		return false, time.Time{}
	}
	log.Printf("[ai] post-market: размечено %d точек, начинаю обучение", labeled)
	if _, err := svc.Train(ctx); err != nil {
		log.Printf("[ai] обучение: %v", err)
		return false, time.Time{}
	}
	log.Printf("[ai] обучение завершено")
	return true, completedDay
}

// runAILoop — фоновый цикл ИИ-модуля.
func runAILoop(ctx context.Context, src CandleSource, stocks []Stock, svc *ai.Service,
	interval, refreshSec int, halfSpread float64) {
	cfg := svc.Config()
	interval = cfg.CandleInterval
	if refreshSec <= 0 {
		refreshSec = 60
	}
	// Свечи меняются не чаще своего интервала; слишком частый опрос ИИ создает
	// лишнюю нагрузку и может мешать дашборду на большом списке бумаг.
	minRefresh := 60
	if cfg.CandleInterval > 10 {
		minRefresh = 180
	}
	if refreshSec < minRefresh {
		refreshSec = minRefresh
	}
	// Сначала восстанавливаем ring buffer из диска. Это не блокирует запуск дашборда,
	// но сразу подготавливает данные для рекомендаций без повторной загрузки истории.
	svc.RestoreRings(ctx)
	// Первый сбор выполняется сразу, чтобы дашборд не ждал до первого тика.
	aiRefreshOnce(ctx, src, stocks, svc, interval, halfSpread)
	var lastDaily time.Time
	ticker := time.NewTicker(time.Duration(refreshSec) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		aiRefreshOnce(ctx, src, stocks, svc, interval, halfSpread)
		if _, err := svc.UpdateFeedback(time.Now()); err != nil {
			log.Printf("[ai] обратная связь: %v", err)
		}
		// Разметка/обучение — один раз для каждого завершившегося торгового дня.
		completedDay := aiCompletedTradingDay(svc.Config(), time.Now())
		if !completedDay.Equal(lastDaily) {
			if ran, day := aiDailyJob(ctx, svc, false); ran {
				lastDaily = day
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// aiBackfillAndTrain историческая загрузка (обычно за год), разметка и обучение.
// Вызывается по флагам --ai-backfill/--ai-train-only и может работать долго:
// MOEX отдаёт минутные свечи страницами.
func aiBackfillAndTrain(ctx context.Context, src CandleSource, stocks []Stock, svc *ai.Service,
	days, interval int, halfSpread float64, waitBetween time.Duration) error {
	cfg := svc.Config()
	from := time.Now().AddDate(0, 0, -int(days)-1)
	tickers := aiTickers(stocks, svc)
	tickersCount := len(tickers)
	for i, ticker := range tickers {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		candles, err := src.Candles(ctx, ticker, cfg.CandleInterval, from, time.Now())
		if err != nil {
			log.Printf("[ai-backfill] %s: %v", ticker, err)
			continue
		}
		conv := toAICandles(completedCandles(candles, cfg.CandleInterval, time.Now()))
		snaps := make([]ai.Snapshot, 0, len(conv))
		lookback := cfg.FeatureWindow * 2
		if lookback < 80 {
			lookback = 80
		}
		for j := range conv {
			start := 0
			if j > lookback {
				start = j - lookback
			}
			snaps = append(snaps, ai.SnapshotFromCandles(ticker, conv[start:j+1], cfg.CandleInterval, halfSpread))
		}
		if _, err := svc.ObserveBatch(snaps, time.Now()); err != nil {
			return err
		}
		log.Printf("[ai-backfill] %d/%d %s: %d свечей", i+1, tickersCount, ticker, len(candles))
		if waitBetween > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(waitBetween):
			}
		}
	}
	log.Printf("[ai-backfill] разметка всех дней")
	if _, err := svc.LabelAll(ctx); err != nil {
		return err
	}
	log.Printf("[ai-backfill] обучение модели")
	_, err := svc.Train(ctx)
	return err
}
