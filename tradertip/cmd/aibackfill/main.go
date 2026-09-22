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
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/aistrat"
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
	forecastNet := flag.Bool("forecast-net", false, "обучить только отдельную нейросеть прогноза графика (forecast_net) из существующих raw и выйти (без сети/разметки)")
	forecastWSelf := flag.Bool("forecast-wself", false, "walk-forward САМООБУЧЕНИЕ нейросети прогноза графика: перебрать все дни raw за последние ~2 года по всем акциям в хронологическом порядке, для каждого дня построить прогноз текущей моделью, сравнить с реальным графиком (самоанализ) и периодически переобучать сеть (самообучение); сохраняет финальную модель + калибровку смещения и печатает отчёт об эволюции точности")
	wselfDays := flag.Int("wself-days", 730, "--forecast-wself: сколько календарных дней истории покрыть (~2 года)")
	wselfWarmup := flag.Int("wself-warmup", 120, "--forecast-wself: календарных дней с начала — стартовая модель")
	wselfWindow := flag.Int("wself-window", 180, "--forecast-wself: скользящее окно (календарных дней) обучения при переобучении")
	wselfBlock := flag.Int("wself-block", 14, "--forecast-wself: частота переобучения — каждые N календарных дней")
	costPct := flag.Float64("cost-pct", 0.3, "полная издержка круглой сделки в % от цены (2×спред/скольжение + 2×комиссия) — для нет-оценки")
	sweepIntervals := flag.String("sweep-intervals", "", "свип по интервалам свечи через запятую (напр. 1,5,10,60): качает данные по каждому, обучает и печатает по нет-прибыльности после издержек; реальные raw/labeled НЕ трогает (работает во временном каталоге)")
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// Конфиг ИИ-модуля (дефолты или файл).
	aiCfg, err := aistrat.Load(*aiConfigPath)
	if err != nil {
		log.Fatalf("конфиг ИИ: %v", err)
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

	// Walk-forward САМООБУЧЕНИЕ нейросети прогноза графика: реплей всей истории raw в
	// хронологическом порядке — прогноз каждого дня текущей моделью, сравнение с реальным
	// графиком (самоанализ) и периодическое переобучение (самообучение). См. report.
	if *forecastWSelf {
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
	// forecast_net.json — не трогает сети и размеченные данные.
	if *forecastNet {
		log.Print("режим --forecast-net: обучаю нейросеть прогноза графика из raw")
		n, ferr := ai.TrainForecastNet()
		if ferr != nil {
			log.Fatalf("нейросеть прогноза: %v", ferr)
		}
		fmt.Printf("\nГотово (forecast-net): обучено примеров=%d, модель сохранена — живой процесс подхватит при --ai-strategy.\n", n)
		return
	}

	// Чистый старт (только для полного прогона): пересобираем размеченный датасет и модель
	// с нуля. Файл датасета усекаем, модель удаляем — backfill и есть первоисточник для
	// этих дат (иначе повторный запуск задвоил бы точки и обучение сместилось бы).
	// В режиме --retrain-only сброс НЕ делаем — он как раз читает существующий датасет.
	if *retrainOnly {
		log.Print("режим --retrain-only: переобучаю из размеченного датасета на диске (без сети)")
		nTr, nVal, eval := ai.RetrainFromDisk(time.Time{})
		log.Printf("Обучение (retrain-only): train=%d val=%d", nTr, nVal)
		if eval != nil {
			log.Printf("Оценка (N=%d): Buy precision=%.3f recall=%.3f F1=%.3f | Sell precision=%.3f recall=%.3f F1=%.3f",
				eval.N, eval.PrecisionBuy, eval.RecallBuy, eval.F1Buy,
				eval.PrecisionSell, eval.RecallSell, eval.F1Sell)
		}
		fmt.Printf("\nГотово (retrain-only): модель сохранена. Датасет на диске: %d строк.\n", ai.DatasetSize())
		return
	}
	// Свип по интервалам: сравниваем нет-прибыльность после издержек. Работаем во
	// временном каталоге, чтобы НЕ трогать реальные raw/labeled/model.
	if *sweepIntervals != "" {
		runSweep(tickers, *sweepIntervals, *costPct, *daysBack, aiCfg, client, log.Default())
		return
	}

	for _, sub := range []string{"labeled", "models"} {
		if dir, derr := aiCfg.Dir(sub); derr == nil {
			if sub == "labeled" {
				_ = os.RemoveAll(dir) // датасет теперь подкаталогами — чистим весь каталог
			} else {
				_ = os.Remove(filepath.Join(dir, "model.json"))
			}
		}
	}

	log.Printf("качаю данные по %d акциям с бар-интервалом %d мин", len(tickers), *interval)

	// Начало окна: --days назад с запасом на прогрев индикаторов (модуль сам требует ~120 баров).
	from := time.Now().AddDate(0, 0, -(*daysBack + 4)).Truncate(24 * time.Hour)

	totalPts := backfillTickers(ai, tickers, *interval, from, client, log.Default())
	if totalPts == 0 {
		log.Fatal("размеченных точек нет — нечего обучать (проверьте --interval/--days и сетевой доступ к MOEX)")
	}

	nTr, nVal, eval, net := ai.TrainBackfillNet(*costPct)
	log.Printf("Обучение backfill: train=%d val=%d", nTr, nVal)
	printEval(log.Default(), eval, net)
	// TrainBackfillNet обучает модель в памяти, но НЕ сохраняет её — персистим явно.
	if err := ai.SaveModel(); err != nil {
		log.Fatalf("сохранить модель: %v", err)
	}
	fmt.Printf("\nГотово: датасет= %d размеченных точек, модель сохранена (загрузка живым процессом на --ai-strategy).\n", ai.DatasetSize())
}

// backfillTickers — общая загрузка + разметка по всем тикерам за окно [from, now]
// с заданным интервалом свечи. Возвращает суммарное число размеченных точек.
func backfillTickers(ai *aistrat.AIStrategy, tickers []string, interval int, from time.Time, client *moex.Client, lg *log.Logger) int {
	ctx := context.Background()
	total := 0
	for _, tk := range tickers {
		mc, cerr := client.Candles(ctx, tk, interval, from, time.Now())
		if cerr != nil {
			lg.Printf("WARN %s: %v", tk, cerr)
			continue
		}
		if len(mc) == 0 {
			lg.Printf("WARN %s: свечей за окно нет", tk)
			continue
		}
		bars := make([]aistrat.Bar, 0, len(mc))
		for _, c := range mc {
			bars = append(bars, aistrat.Bar{
				Time: c.Begin, Open: c.Open, High: c.High, Low: c.Low,
				Close: c.Close, Volume: float64(c.Volume),
			})
		}
		pts := ai.BackfillTicker(tk, bars)
		total += pts
		lg.Printf("Тикер %-5s свечей=%d размечено=%d", tk, len(mc), pts)
	}
	return total
}

// runSweep — свип по интервалам свечи: для каждого качает данные, заново собирает
// датасет (во временном каталоге), обучает и печатает ЧИСТУЮ нет-прибыльность.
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
		ai := aistrat.NewAIStrategy(cfg, func(s string) {})
		pts := backfillTickers(ai, tickers, iv, from, client, lg)
		if pts == 0 {
			fmt.Fprintf(buf, "%-8s точек=0 (нет данных/разметки)\n", fmt.Sprintf("%dм", iv))
			continue
		}
		nTr, nVal, eval, net := ai.TrainBackfillNet(costPct)
		buy, sell := "нет", "нет"
		if net != nil {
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
	fmt.Printf("\n=== Свип интервалов (после издержки %.2f%%/сделку) ===\n%s\n", costPct, buf.String())
	fmt.Printf("NET>0 означает: сигналы в среднем перекрывают издержки. Выбирайте интервал с наибольшим устойчивым NET.\n")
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
	if net != nil {
		lg.Printf("Нет-оценка после издержек: BUY  средн.=%+.3f%%/сигнал, хит=%d%% (N=%d) | SELL  средн.=%+.3f%%/сигнал, хит=%d%% (N=%d)",
			net.BuyNetPct, int(net.BuyHitNet*100), net.BuyN, net.SellNetPct, int(net.SellHitNet*100), net.SellN)
	}
}
