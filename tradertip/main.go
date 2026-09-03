// Command tradertip — консольное приложение, которое в реальном времени
// рассчитывает и показывает рекомендацию по торговле акцией российского рынка
// (по умолчанию — Сбербанк, SBER) на основе технических индикаторов.
//
// Данные берутся из бесплатного публичного API Московской биржи (MOEX ISS),
// поэтому приложение работает без регистрации и платных ключей.
//
// Опционально можно включить автоторговлю через API Т-Инвестиций (--trade):
// приложение выполняет заявки по сигналам стратегии и мониторит позиции.
// По умолчанию — безопасный ручной режим (--execute manual): рекомендации
// выводятся списком и исполняются после подтверждения в веб-интерфейсе.
//
// Примеры запуска:
//
//	go run . --ticker SBER --interval 1 --refresh 30
//	go run . --web --trade --broker paper            // автоторговля на бумажном портфеле
//	go run . --web --trade --broker tinkoff --live   // реальный брокерский счёт
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

const (
	clearScreen = "\033[2J\033[H"
	// ANSI-цвета для сигналов.
	colorGreen  = "\033[32m"
	colorRed    = "\033[31m"
	colorYellow = "\033[33m"
	colorReset  = "\033[0m"
)

func main() {
	ticker := flag.String("ticker", "SBER", "тикер бумаги на MOEX (например SBER, GAZP, LKOH)")
	interval := flag.Int("interval", 1, "интервал свечи в минутах (1 — внутридневной, 60 — часовой, 1440 — дневной)")
	fast := flag.Int("fast", 9, "период быстрой скользящей средней")
	slow := flag.Int("slow", 21, "период медленной скользящей средней")
	rsiPeriod := flag.Int("rsi", 14, "период RSI")
	refresh := flag.Int("refresh", 30, "период опроса в секундах")
	daysBack := flag.Int("history", 1, "сколько дней назад начинать загрузку свечей")
	once := flag.Bool("once", false, "выполнить один цикл и выйти (без цикла реального времени)")
	strategyName := flag.String("strategy", "composite", "стратегия: composite | combined | macd | bollinger")
	backtestFlag := flag.Bool("backtest", false, "прогнать бэктест по загруженным свечам и показать метрики")
	webFlag := flag.Bool("web", false, "запустить web-дашборд для списка акций")
	addr := flag.String("addr", "127.0.0.1:8080", "адрес HTTP-сервера дашборда")
	configPath := flag.String("config", "config.json", "путь к JSON-конфигу списка акций (отсутствует → встроенный список)")
	buyBuffer := flag.Float64("buy-buffer", 0.005, "буфер ниже рынка для цены покупки (доля, напр. 0.005 = 0.5%)")
	sellBuffer := flag.Float64("sell-buffer", 0.005, "буфер выше рынка для цены продажи (доля)")
	portfolioPath := flag.String("portfolio", "portfolio.json", "путь к файлу локального хранилища портфеля и депозита")

	brokerKind := flag.String("broker", "paper", "брокер для автоторговли: paper | tinkoff")
	token := flag.String("token", "", "API-токен Т-Инвестиций (приоритет над файлом)")
	tokenFile := flag.String("token-file", "token", "путь к локальному файлу с API-токеном Т-Инвестиций")
	account := flag.String("account", "", "идентификатор счёта Т-Инвестиций (пусто → авто-выбор/новый в песочнице)")
	sandbox := flag.Bool("sandbox", true, "работать с песочницей Т-Инвестиций (виртуальные деньги)")
	live := flag.Bool("live", false, "боевой контур Т-Инвестиций (реальные заявки)")
	tradeFlag := flag.Bool("trade", false, "включить автоторговлю")
	executeMode := flag.String("execute", "manual", "режим исполнения рекомендаций: manual (вручную) | auto")
	cooldown := flag.Duration("cooldown", 10*time.Minute, "интервал повторной покупки по одной бумаге")
	takeProfit := flag.Bool("takeprofit", false, "продавать также при достижении целевой цены")
	maxShare := flag.Float64("max-share", 0.2, "максимальная доля свободного капитала на одну бумагу")
	figiCache := flag.String("figi-cache", "figi_cache.json", "файл кэша FIGI (пусто → без кэша)")
	journalPath := flag.String("journal", "journal.json", "файл журнала автоторговли")
	flag.Parse()

	if *fast >= *slow {
		fmt.Println("параметр -fast должен быть меньше -slow")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client := moex.New(20 * time.Second)

	var ind strategy.Indicator
	switch *strategyName {
	case "composite":
		ind = strategy.NewComposite()
	case "combined":
		ind = &strategy.Combined{Fast: *fast, Slow: *slow, RSI: *rsiPeriod}
	case "macd":
		ind = strategy.NewMACD()
	case "bollinger":
		ind = strategy.NewBollinger()
	default:
		fmt.Printf("неизвестная стратегия %q (допустимо: composite, combined, macd, bollinger)\n", *strategyName)
		os.Exit(2)
	}

	fmt.Printf("%sОнлайн-советник tradertip%s\n", colorYellow, colorReset)
	fmt.Printf("Бумага: %s | интервал свечи: %d мин | стратегия: %s | опрос каждые %d с\n\n",
		strings.ToUpper(*ticker), *interval, *strategyName, *refresh)

	// Автоторговля и/или web-дашборд требуют список акций, бумажный портфель
	// для ручных операций UI и брокера (paper | tinkoff) для движка.
	var err error
	stocks := []Stock(nil)
	if *webFlag || *tradeFlag {
		stocks, err = loadStocks(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	var br broker.Broker
	var jn *broker.Journal
	var pf *Portfolio
	needLive := *tradeFlag || (*webFlag && *brokerKind == "tinkoff")

	if *webFlag {
		pf, err = NewPortfolio(*portfolioPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	if *tradeFlag || needLive {
		jn = broker.NewJournal(*journalPath)
		switch *brokerKind {
		case "paper":
			if pf == nil {
				pf, err = NewPortfolio(*portfolioPath)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
			br = &paperBroker{pf: pf}
		case "tinkoff":
			endpoint := broker.EndpointSandbox
			if *live || !*sandbox {
				endpoint = broker.EndpointProd
			}
			tok, src := resolveToken(*token, *tokenFile, os.Getenv("TINKOFF_TOKEN"))
			fmt.Fprintf(os.Stderr, "Токен Т-Инвестиций: %s\n", src)
			if tok == "" {
				fmt.Fprintln(os.Stderr, "токен не найден: задайте --token, --token-file или TINKOFF_TOKEN")
			}
			refs := make([]broker.Ref, 0, len(stocks))
			for _, s := range stocks {
				refs = append(refs, broker.Ref{Ticker: s.Ticker, Tinkoff: s.TinkoffTicker()})
			}
			br, err = broker.NewTinkoff(ctx, broker.TinkoffConfig{
				Token: tok, Endpoint: endpoint, AccountID: *account,
				Watchlist: refs, FigiCache: *figiCache, FigiCacheSave: true,
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				if *tradeFlag {
					os.Exit(1)
				}
			}
		default:
			fmt.Printf("неизвестный брокер %q (допустимо: paper, tinkoff)\n", *brokerKind)
			os.Exit(2)
		}
	}

	engCfg := EngineConfig{
		TakeProfit: *takeProfit,
		Cooldown:   *cooldown,
		MaxShare:   *maxShare,
		Manual:     *executeMode != "auto",
	}

	// При запуске с брокером Т-Инвестиций (реальный токен) синхронизируем
	// локальный профиль portfolio.json с фактическими позициями и балансом счёта,
	// чтобы список купленных бумаг в профиле соответствовал реальному.
	if pf != nil {
		if tk, ok := br.(*broker.Tinkoff); ok {
			if err := syncPortfolioFromBroker(pf, tk); err != nil {
				fmt.Fprintf(os.Stderr, "предупреждение: синхронизация профиля: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "Профиль синхронизирован со счётом %s: %d позиций, баланс %.2f ₽\n",
					tk.Name(), len(pf.Snapshot()), pf.GetDeposit())
			}
		}
	}

	// Режим web-дашборда: список акций из конфига, HTTP-сервер со звуками.
	if *webFlag {
		var eng *Engine
		if *tradeFlag && br != nil {
			eng = NewEngine(engCfg, br, jn)
			go runTrade(ctx, client, ind, stocks, eng,
				time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
		}
		d := newDashboard(stocks, client, ind, pf, br, jn, eng, *refresh, *interval, *daysBack, *buyBuffer, *sellBuffer, *addr)
		runWeb(ctx, d)
		return
	}

	// Режим чистого автотрейдера (без web-интерфейса).
	if *tradeFlag && br != nil {
		runTrade(ctx, client, ind, stocks, NewEngine(engCfg, br, jn),
			time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
		return
	}

	// Ранняя проверка тикера: выводим название и последнюю цену до цикла.
	if price, name, err := client.LastPrice(ctx, *ticker); err != nil {
		fmt.Printf("предупреждение: %v\n", err)
	} else {
		fmt.Printf("Последняя цена %s: %.2f ₽ (%s)\n\n", *ticker, price, name)
	}

	// Режим бэктеста: загружаем историю, прогоняем стратегию и выходим.
	if *backtestFlag {
		candles, err := client.Candles(ctx, *ticker, *interval, time.Now().AddDate(0, 0, -*daysBack), time.Now())
		if err != nil {
			fmt.Printf("ошибка загрузки данных: %v\n", err)
			os.Exit(1)
		}
		Backtest(ind, candles)
		return
	}

	first := true
	for {
		if !first {
			fmt.Print(clearScreen)
			fmt.Printf("%sОнлайн-советник tradertip • %s %s%s\n",
				colorYellow, strings.ToUpper(*ticker), time.Now().Format("15:04:05"), colorReset)
		}
		first = false

		run(ctx, client, ind, *ticker, *interval, *daysBack)
		if *once {
			return
		}
		fmt.Printf("\n(обновление каждые %d с; Ctrl+C — выход)\n", *refresh)

		select {
		case <-ctx.Done():
			fmt.Println("\nЗавершение.")
			return
		case <-time.After(time.Duration(*refresh) * time.Second):
		}
	}
}

// run — один цикл: загружает свечи, считает индикаторы и печатает сигнал.
func run(ctx context.Context, client *moex.Client, ind strategy.Indicator, ticker string, interval, daysBack int) {
	from := time.Now().AddDate(0, 0, -daysBack)
	candles, err := client.Candles(ctx, ticker, interval, from, time.Now())
	if err != nil {
		fmt.Printf("ошибка загрузки данных: %v\n", err)
		return
	}

	prices := make([]float64, 0, len(candles))
	lastVolume := 0
	lastTime := time.Time{}
	for _, c := range candles {
		prices = append(prices, c.Close)
		if c.Begin.After(lastTime) {
			lastTime = c.Begin
			lastVolume = c.Volume
		}
	}

	if len(prices) == 0 {
		fmt.Println("свечей за выбранный период нет (рынок может быть закрыт).")
		return
	}

	sig, reason := ind.Signal(prices)
	last := prices[len(prices)-1]
	change := 0.0
	if len(prices) > 1 {
		change = (last - prices[len(prices)-2]) / prices[len(prices)-2] * 100
	}

	switch sig {
	case strategy.Buy:
		fmt.Printf("%sСигнал: %s %s\n", colorGreen, sig, colorReset)
	case strategy.Sell:
		fmt.Printf("%sСигнал: %s %s\n", colorRed, sig, colorReset)
	default:
		fmt.Printf("%sСигнал: %s %s\n", colorYellow, sig, colorReset)
	}

	fmt.Printf("Цена: %.2f ₽ (%.2f%% за свечу)\n", last, change)
	fmt.Printf("Обоснование: %s\n", reason)
	if !lastTime.IsZero() {
		fmt.Printf("Последняя свеча: %s (объём %d)\n", lastTime.Format("2006-01-02 15:04"), lastVolume)
	}
}

// resolveToken определяет API-токен по приоритету: флаг --token, затем файл
// --token-file (локальное хранилище), затем переменная окружения. Возвращает
// сам токен и человекочитаемый источник (для лога).
func resolveToken(cli, file, env string) (string, string) {
	if cli != "" {
		return cli, "из флага --token"
	}
	if v := readTokenFile(file); v != "" {
		return v, "из файла " + file
	}
	if env != "" {
		return env, "из переменной TINKOFF_TOKEN"
	}
	return "", "не найден"
}

// readTokenFile читает API-токен из локального файла (ведущие/хвостовые
// пробелы и переводы строк обрезаются). Отсутствующий/пустой файл — пустая
// строка (токен не задан).
func readTokenFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
