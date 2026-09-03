// Command tradertip — консольное приложение, которое в реальном времени
// рассчитывает и показывает рекомендацию по торговле акцией российского рынка
// (по умолчанию — Сбербанк, SBER) на основе технических индикаторов.
//
// Данные берутся из бесплатного публичного API Московской биржи (MOEX ISS),
// поэтому приложение работает без регистрации и платных ключей.
//
// Пример запуска:
//
//	go run . --ticker SBER --interval 1 --refresh 30
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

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

	// Режим web-дашборда: список акций из конфига, HTTP-сервер со звуками.
	if *webFlag {
		stocks, err := loadStocks(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		pf, err := NewPortfolio(*portfolioPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		d := newDashboard(stocks, client, ind, pf, *refresh, *interval, *daysBack, *buyBuffer, *sellBuffer, *addr)
		runWeb(ctx, d)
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
