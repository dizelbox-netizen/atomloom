// Command aibackfill — наполнение ИИ-модуля (internal/aistrat) историческими
// данными за последние ~2 недели торговых дней, разметка точек покупки/продажи
// (Блок 2) и обучение модели (Блок 3).
//
// Как работает:
//   - список акций берётся из config.json приложения (15 голубых фишек) или из --list;
//   - для каждого тикера качаются свечи за [--days, today] с запасом на прогрев
//     индикаторов, и вызывается aistrat.BackfillTicker: индикаторы + выходы набора
//     стратегий, сырые файлы дней, разметка и накопление датасета;
//   - aistrat.TrainBackfill обучает модель на окне (последние window_days, валидация —
//     последние val_days) и сохраняет её в <data_dir>/models/model.json.
//
// После backfill живой запуск с --ai-strategy подхватит сохранённую модель и будет
// давать реально-временные рекомендации сразу (а не после первого EOD).
//
// Запуск:
//
//	go run ./cmd/aibackfill --config config.json --days 12
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/console"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

// stockCfg — одна запись списка акций приложения (config.json: массив {ticker,...}).
type stockCfg struct {
	Ticker string `json:"ticker"`
}

func main() {
	configPath := flag.String("config", "config.json", "путь к JSON-конфигу списка акций (как у приложения)")
	aiConfigPath := flag.String("ai-config", "", "путь к конфигу ИИ-модуля (пусто — дефолты)")
	interval := flag.Int("interval", 5, "интервал свечи, мин (равен --interval приложения при сборе)")
	daysBack := flag.Int("days", 12, "сколько календарных дней назад начать наполнение (~2 недели торговых = 12 календарных + запас на индикаторы)")
	list := flag.String("list", "", "тикеры через запятую (по умолчанию — из --config)")
	rps := flag.Float64("rps", 4, "предел запросов/с к MOEX")
	retrainOnly := flag.Bool("retrain-only", false, "не качать данные, а переобучить модель из уже размеченного labeled/<год>/<мес>/<день>/<ticker>.txt")
	resume := flag.Bool("resume", false, "продолжить сохранённый план с теми же окном, источниками и подтверждёнными участками; raw filename не означает готовность")
	forecastNet := flag.Bool("forecast-net", false, "обучить только отдельную нейросеть прогноза графика (forecast_net) из существующих raw и выйти (без сети/разметки)")
	rawRetrain := flag.Int("raw-retrain", 0, "переобучить из имеющихся raw БЕЗ сети: переразметить дни за N календарных дней назад (заново считаются признаки, включая KnifeLows) и обучить модель; 0 — выключено. В отличие от --retrain-only (читает старый labeled без нового признака) пересчитывает признаки на сырых данных.")
	forecastWSelf := flag.Bool("forecast-wself", false, "walk-forward САМООБУЧЕНИЕ нейросети прогноза графика: перебрать все дни raw за последние ~2 года по всем акциям в хронологическом порядке, для каждого дня построить прогноз текущей моделью, сравнить с реальным графиком (самоанализ) и периодически переобучать сеть (самообучение); сохраняет финальную модель + калибровку смещения и печатает отчёт об эволюции точности")
	wselfDays := flag.Int("wself-days", 730, "--forecast-wself: сколько календарных дней истории покрыть (~2 года)")
	wselfWarmup := flag.Int("wself-warmup", 120, "--forecast-wself: календарных дней с начала — стартовая модель")
	wselfWindow := flag.Int("wself-window", 180, "--forecast-wself: скользящее окно (календарных дней) обучения при переобучении")
	wselfBlock := flag.Int("wself-block", 14, "--forecast-wself: частота переобучения — каждые N календарных дней")
	shapeEval := flag.Bool("shape-eval", false, "walk-forward ОЦЕНКА ТОЧНОСТИ shape-прогноза (основной график «ИИ-прогноз»): прогнать профиль «типичного дня» (плюс веса свежести, фильтр выбросов и аналоговые дни kNN) по истории raw as-of — без заглядывания в будущее, сравнить с фактом (RMSE против базы «флэт от цены», направление, терминальная цена) и сохранить СОБСТВЕННУЮ калибровку смещения shape_calib.json")
	shapeEvalDays := flag.Int("shape-eval-days", 120, "--shape-eval: сколько календарных дней истории оценивать")
	shapeEvalBlock := flag.Int("shape-eval-block", 14, "--shape-eval: размер блока накопления калибровки (календарных дней)")
	costPct := flag.Float64("cost-pct", 0.3, "заявленная издержка круглой сделки, %; доходность требует отдельного бэктеста исполнений")
	sweepIntervals := flag.String("sweep-intervals", "", "свип интервалов свечи через запятую (напр. 1,5,10,60): обучение и диагностика классификации во временном каталоге; доходность по разметке не вычисляется")
	exportTraining := flag.String("export-training", "", "экспорт снимка обучения в НОВЫЙ каталог и выход, без сети")
	trainingVersion := flag.String("training-version", "", "точная сохранённая версия для --export-training; пусто — текущая")
	trainingStatus := flag.Bool("training-status", false, "JSON версии обучающего хранилища и выход, без сети")
	historyStatus := flag.Bool("history-import-status", false, "показать ID незавершённого исторического импорта и выйти без сети/обучения")
	retireHistory := flag.String("retire-history-import", "", "точный ID отменяемого исследовательского импорта; сохраняет данные/модели и все промежуточные объекты")
	retireReason := flag.String("retire-reason", "", "обязательная причина для --retire-history-import")
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// Конфиг ИИ-модуля (дефолты или файл).
	aiCfg, err := aistrat.Load(*aiConfigPath)
	if err != nil {
		log.Fatalf("конфиг ИИ: %v", err)
	}
	if *historyStatus || *retireHistory != "" {
		ai := aistrat.NewAIStrategy(aiCfg, func(line string) { log.Print(line) })
		if *retireHistory != "" {
			if err := ai.RetireHistoricalArchiveContext(context.Background(), *retireHistory, *retireReason); err != nil {
				log.Fatal(err)
			}
			fmt.Println("historical import retired request=" + *retireHistory)
			return
		}
		id, err := ai.HistoricalArchivePendingContext(context.Background())
		if err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"pendingRequest": id, "scope": "research_only", "liveApproved": false}); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *exportTraining != "" {
		if err := aistrat.ExportTrainingSnapshotAt(aiCfg, *exportTraining, *trainingVersion); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *trainingStatus {
		state, err := aistrat.TrainingSnapshotInfo(aiCfg)
		if err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(state); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *rawRetrain > aiCfg.Model.CatchUpWindowDays {
		aiCfg.Model.CatchUpWindowDays = *rawRetrain
	}

	// Список акций.
	var tickers []string
	if *list != "" {
		for _, t := range strings.Split(*list, ",") {
			if t = strings.TrimSpace(t); t != "" {
				tickers = append(tickers, t)
			}
		}
	} else {
		b, rerr := os.ReadFile(*configPath)
		if rerr != nil {
			log.Fatalf("прочитать %s: %v", *configPath, rerr)
		}
		var stocks []stockCfg
		if jerr := json.Unmarshal(b, &stocks); jerr != nil {
			log.Fatalf("разобрать %s (нужен массив {ticker,...}): %v", *configPath, jerr)
		}
		for _, s := range stocks {
			if s.Ticker != "" {
				tickers = append(tickers, s.Ticker)
			}
		}
	}
	if len(tickers) == 0 {
		log.Fatal("список акций пуст: укажите --list или заполните --config")
	}
	log.Printf("акций: %d (%s)", len(tickers), strings.Join(tickers, ", "))

	client := moex.NewResilient(20*time.Second,
		datacenter.RetryOpts{Attempts: 6, BaseDelay: 400 * time.Millisecond, MaxDelay: 3 * time.Second}, *rps)
	ai := aistrat.NewAIStrategy(aiCfg, func(s string) { log.Print(s) })

	// Walk-forward ОЦЕНКА ТОЧНОСТИ shape-прогноза: реплей истории as-of — прогноз остатка
	// дня на каждые ~30 минут дня строится только по предыдущим дням, метрики точности
	// против базы «флэт от цены» и калибровка смещения по (тикер, час) → shape_calib.json.
	if *shapeEval {
		console.Banner("tradertip — оценка точности ИИ-прогноза", "walk-forward по raw: реплей as-of, метрики против базы «флэт»")
		log.Print("режим --shape-eval: walk-forward оценка точности shape-прогноза по raw")
		rep, serr := ai.WalkForwardShape(filepath.Join(aiCfg.BaseDir(), "raw"), *shapeEvalDays, *shapeEvalBlock)
		if serr != nil {
			log.Fatalf("walk-forward оценка shape-прогноза: %v", serr)
		}
		fmt.Println(rep.Summary())
		return
	}

	// Walk-forward САМООБУЧЕНИЕ нейросети прогноза графика: реплей всей истории raw в
	// хронологическом порядке — прогноз каждого дня текущей моделью, сравнение с реальным
	// графиком (самоанализ) и периодическое переобучение (самообучение). См. report.
	if *forecastWSelf {
		console.Banner("tradertip — самообучение нейросети прогноза", "walk-forward по raw: прогноз дня текущей моделью и сверка с фактом")
		log.Print("режим --forecast-wself: walk-forward самообучение нейросети прогноза графика по raw")
		rep, wferr := ai.WalkForwardForecast(filepath.Join(aiCfg.BaseDir(), "raw"),
			*wselfDays, *wselfWarmup, *wselfWindow, *wselfBlock)
		if wferr != nil {
			log.Fatalf("walk-forward самообучение: %v", wferr)
		}
		fmt.Println(rep.Summary())
		return
	}

	// Отдельная нейросеть прогноза графика: читает накопленный raw и тренирует
	// согласованный набор прогноза — не получает котировки по сети и не меняет labeled.
	if *forecastNet {
		console.Banner("tradertip — обучение нейросети прогноза графика", "источник: накопленный raw → согласованный снимок прогноза")
		log.Print("режим --forecast-net: обучаю нейросеть прогноза графика из raw")
		n, ferr := ai.TrainForecastNet()
		if ferr != nil {
			log.Fatalf("нейросеть прогноза: %v", ferr)
		}
		console.Status("ok", fmt.Sprintf("обучено примеров=%d, параметры сохранены; допуск к торговле требует независимой проверки", n))
		return
	}

	// Existing dataset/model versions are retained. The dedicated disk mode
	// reads saved labels; a new import does not imply an automatic reset.
	if *retrainOnly {
		log.Print("режим --retrain-only: переобучаю из размеченного датасета на диске (без сети)")
		info, err := aistrat.TrainingSnapshotInfo(aiCfg)
		if err != nil {
			log.Fatal("снимок обучения недоступен: ", err)
		}
		if _, err := ai.ReloadResearchTrainingContext(context.Background(), info["version"].(string)); err != nil {
			log.Fatal("загрузка исследовательского снимка: ", err)
		}
		nTr, nVal, eval := ai.RetrainFromDisk(time.Time{})
		log.Printf("Обучение (retrain-only): train=%d val=%d", nTr, nVal)
		if nTr == 0 {
			log.Fatal("модель не обновлена: нет train либо публикация отклонена; см. журнал")
		}
		if eval != nil {
			log.Printf("Оценка (N=%d): Buy precision=%.3f recall=%.3f F1=%.3f | Sell precision=%.3f recall=%.3f F1=%.3f",
				eval.N, eval.PrecisionBuy, eval.RecallBuy, eval.F1Buy,
				eval.PrecisionSell, eval.RecallSell, eval.F1Sell)
		}
		fmt.Printf("\nГотово (retrain-only): модель сохранена. Датасет на диске: %d строк.\n", ai.DatasetSize())
		return
	}
	// Переобучение из СЫРЫХ данных (без сети): переразметка дней окна заново пересчитывает
	// признаки, включая KnifeLows «трёх минимумов», и обучает модель. В отличие от
	// --retrain-only, который читает старый labeled без нового признака, такой прогон
	// «оживляет» признак на реальных барах и даёт модели возможность его выучить.
	if *rawRetrain > 0 {
		log.Printf("режим --raw-retrain: переразметка raw за %d календарных дней и переобучение (без сети)", *rawRetrain)
		if err := clearLabeledCoverage(ai, *rawRetrain); err != nil {
			log.Fatal(err)
		}
		// startRecording выставляет каталог сырых данных рекордера (без него офлайн-
		// чтение raw для переразметки пустое). getDayData теперь устойчив и сам, но
		// это лишний предохранитель.
		ai.Open()
		rep := ai.CatchUpRetrain()
		fmt.Println(rep.Summary())
		if rep.Error != "" || !rep.ModelTrained {
			log.Fatal("raw-retrain: модель не обновлена; см. отчёт")
		}
		if err := ai.SaveModel(); err != nil {
			log.Printf("WARN сохранение модели: %v", err)
		}
		fmt.Printf("Готово (raw-retrain): модель сохранена. Датасет на диске: %d строк.\n", ai.DatasetSize())
		return
	}
	// Свип по интервалам: сравниваем нет-прибыльность после издержек. Работаем во
	// временном каталоге, чтобы НЕ трогать реальные raw/labeled/model.
	if *sweepIntervals != "" {
		runSweep(tickers, *sweepIntervals, *costPct, *daysBack, aiCfg, client, log.Default())
		return
	}

	// Every new import keeps prior store versions/model. Only explicitly
	// acknowledged exact-source partitions may be skipped across restarts.
	root := filepath.Join(aiCfg.BaseDir(), "history-import")
	release, err := lockImportJob(root)
	if err != nil {
		log.Fatal(err)
	}
	defer release()
	configuration, err := ai.ResearchConfigurationID()
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	job, err := openImportJob(ctx, root, configuration, tickers, *interval, *daysBack, *resume, time.Now())
	if err != nil {
		log.Fatal("import plan: ", err)
	}
	result, err := runImportJob(ctx, aiCfg, ai, job, client, func(line string) { log.Print(line) })
	if err != nil || !result.DataComplete {
		log.Fatalf("импорт не завершён: job=%s completed=%d/%d; прогресс сохранён, обучение запрещено: %v", job.id, result.Completed, result.Requested, err)
	}
	if _, err := ai.ReloadResearchTrainingContext(ctx, result.TrainingVersion); err != nil {
		log.Fatal("не удалось загрузить полный исследовательский снимок: ", err)
	}
	trained, err := ai.RetrainImportedStoreContext(ctx, result.TrainingVersion, job.plan.AsOf, job.plan.Tickers)
	if err != nil || !trained.Published || trained.Train == 0 {
		log.Fatalf("модель не обновлена: train=%d, %v", trained.Train, err)
	}
	printEval(log.Default(), trained.Evaluation, trained.Diagnostic)
	fmt.Printf("\nГотово: job=%s, импорт %d/%d; train=%d val=%d, исследовательская модель сохранена. Допуск к исполнению проверяется отдельно.\n", job.id, result.Completed, result.Requested, trained.Train, trained.Validation)

}

// backfillTickers — общая загрузка + разметка по всем тикерам за окно [from, now]
// с заданным интервалом свечи. Возвращает суммарное число размеченных точек.
func backfillTickers(ai *aistrat.AIStrategy, tickers []string, interval int, from time.Time, client *moex.Client, lg *log.Logger) int {
	ctx := context.Background()
	total := 0
	for _, tk := range tickers {
		mc, cerr := client.Candles(ctx, tk, interval, from, time.Now())
		if cerr != nil {
			lg.Printf("ERROR %s: загрузка неполная: %v", tk, cerr)
			return 0
		}
		if len(mc) == 0 {
			lg.Printf("ERROR %s: свечей за окно нет, полнота не доказана", tk)
			return 0
		}
		bars := make([]aistrat.Bar, 0, len(mc))
		for _, c := range mc {
			bars = append(bars, aistrat.Bar{
				Time: c.Begin, Open: c.Open, High: c.High, Low: c.Low,
				Close: c.Close, Volume: float64(c.Volume),
			})
		}
		pts, importErr := importHistoricalSeries(ctx, ai, tk, bars, interval, time.Now())
		if importErr != nil {
			lg.Printf("ERROR %s: импорт не завершён, сохранено размеченных точек=%d: %v", tk, pts, importErr)
			return 0 // The caller must not train or print completion after refusal.
		}
		total += pts
		lg.Printf("Тикер %-5s свечей=%d размечено=%d", tk, len(mc), pts)
	}
	return total
}

type historicalSeriesImporter interface {
	BackfillTickerRangeContext(context.Context, string, []aistrat.Bar, int, time.Time, string) (aistrat.BackfillResult, error)
}

func importHistoricalSeries(ctx context.Context, ai historicalSeriesImporter, ticker string, bars []aistrat.Bar, interval int, asOf time.Time) (int, error) {
	after, total := "", 0
	days := map[string]bool{}
	zone := time.FixedZone("MSK", 3*60*60)
	for _, bar := range bars {
		days[bar.Time.In(zone).Format("2006-01-02")] = true
	}
	// Each continuation must advance through a supplied day. One final metadata
	// invocation is allowed after a committed last day, never an endless retry.
	for call := 0; call < len(days)+2; call++ {
		out, err := ai.BackfillTickerRangeContext(ctx, ticker, bars, interval, asOf, after)
		total += out.Labeled
		if err == nil && out.RemainingDays == 0 {
			return total, nil
		}
		if err == nil {
			return total, fmt.Errorf("import reported incomplete progress without a deferred outcome")
		}
		if !errors.Is(err, aistrat.ErrWorkBudget) || out.NextAfterDay <= after {
			return total, err
		}
		day, parseErr := time.ParseInLocation("2006-01-02", out.NextAfterDay, zone)
		if parseErr != nil || day.Format("2006-01-02") != out.NextAfterDay || !days[out.NextAfterDay] {
			return total, fmt.Errorf("import returned a cursor outside the supplied history")
		}
		after = out.NextAfterDay
	}
	return total, fmt.Errorf("historical import exhausted its finite continuation budget")
}

// runSweep — свип по интервалам свечи: для каждого качает данные, заново собирает
// датасет (во временном каталоге), обучает и печатает классификационную диагностику.
func runSweep(tickers []string, intervals string, costPct float64, daysBack int, aiCfg aistrat.Config, client *moex.Client, lg *log.Logger) {
	var ivs []int
	for _, p := range strings.Split(intervals, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var iv int
		if _, err := fmt.Sscanf(p, "%d", &iv); err == nil && iv > 0 {
			ivs = append(ivs, iv)
		}
	}
	if len(ivs) == 0 {
		lg.Fatal("--sweep-intervals: не задано ни одного валидного интервала")
	}
	lg.Printf("свип по интервалам %v, издержка круглой сделки=%.2f%% (реальные данные не трогаю — временный каталог)", ivs, costPct)
	buf := &strings.Builder{}
	from := time.Now().AddDate(0, 0, -(daysBack + 4)).Truncate(24 * time.Hour)

	for _, iv := range ivs {
		dir, err := os.MkdirTemp("", "ai-sweep")
		if err != nil {
			lg.Printf("WARN MkdirTemp: %v", err)
			continue
		}
		// Копия конфига с временным хранилищем, чтобы свип не засорял реальные данные.
		cfg := aiCfg
		cfg.Storage.Path = dir
		cfg.AnalysisIntervalMin = iv
		ai := aistrat.NewAIStrategy(cfg, func(s string) {})
		pts := backfillTickers(ai, tickers, iv, from, client, lg)
		if pts == 0 {
			fmt.Fprintf(buf, "%-8s точек=0 (нет данных/разметки)\n", fmt.Sprintf("%dм", iv))
			continue
		}
		nTr, nVal, eval, net := ai.TrainBackfillNet(costPct)
		buy, sell := "нет", "нет"
		if net != nil && net.Available {
			buy = fmt.Sprintf("%+.2f%% (хит %d%%)", net.BuyNetPct, int(net.BuyHitNet*100))
			sell = fmt.Sprintf("%+.2f%% (хит %d%%)", net.SellNetPct, int(net.SellHitNet*100))
		}
		f1b, f1s := "—", "—"
		if eval != nil {
			f1b, f1s = fmt.Sprintf("%.2f", eval.F1Buy), fmt.Sprintf("%.2f", eval.F1Sell)
		}
		fmt.Fprintf(buf, "%-8s точек=%-5d train=%d val=%d | F1 buy=%s sell=%s | NET buy=%s sell=%s\n",
			fmt.Sprintf("%dм", iv), pts, nTr, nVal, f1b, f1s, buy, sell)
		_ = os.RemoveAll(dir)
	}
	console.Section(fmt.Sprintf("Свип интервалов · издержки %.2f%%/сделку", costPct))
	fmt.Print(buf.String())
	console.Hint("NET недоступен по разметке: нужны причинный бэктест и исполнения после расходов. F1 не является доходностью.")
}

// printEval печатает классификационную и нет-оценку в лог и консоль.
func printEval(lg *log.Logger, eval *aistrat.EvalResult, net *aistrat.NetEval) {
	if eval == nil {
		lg.Print("Оценки валидации нет (мало данных)")
		return
	}
	lg.Printf("Оценка (N=%d): Buy  precision=%.3f recall=%.3f F1=%.3f | Sell  precision=%.3f recall=%.3f F1=%.3f",
		eval.N, eval.PrecisionBuy, eval.RecallBuy, eval.F1Buy,
		eval.PrecisionSell, eval.RecallSell, eval.F1Sell)
	if net != nil && net.Available {
		lg.Printf("Нет-оценка после издержек: BUY  средн.=%+.3f%%/сигнал, хит=%d%% (N=%d) | SELL  средн.=%+.3f%%/сигнал, хит=%d%% (N=%d)",
			net.BuyNetPct, int(net.BuyHitNet*100), net.BuyN, net.SellNetPct, int(net.SellHitNet*100), net.SellN)
	} else {
		lg.Print("Доходность по разметке не рассчитана: нет подтверждённой модели входов, выходов и исполнения. Нужен отдельный бэктест.")
	}
}

// clearLabeledCoverage changes the versioned view; old bytes are retained.
func clearLabeledCoverage(ai *aistrat.AIStrategy, winDays int) error {
	zone, _ := time.LoadLocation("Europe/Moscow")
	now := time.Now().In(zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	return ai.InvalidateTrainingCoverage(today.AddDate(0, 0, -winDays), today)
}
