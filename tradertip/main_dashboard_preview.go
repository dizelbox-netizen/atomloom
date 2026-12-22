package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// The preview uses the regular dashboard handlers without a broker or workers
// for orders or training. A copy of the AI archive can be supplied separately.
func runDashboardPreview(ctx context.Context, args []string, stderr io.Writer) error {
	f := flag.NewFlagSet("dashboard-preview", flag.ContinueOnError)
	f.SetOutput(stderr)
	addr := f.String("addr", defaultDashboardAddr, "локальный адрес предпросмотра")
	stocksPath := f.String("config", "", "список бумаг для карты")
	aiConfig := f.String("ai-config", "", "конфигурация ИИ с путём к копии архива")
	ai2File := f.String("ai2-file", "", "сохранённая публикация ИИ2")
	publicHistory := f.Bool("public-history", false, "загружать свечи для графиков из MOEX ISS по запросу")
	publicMarket := f.Bool("public-market", false, "обновлять котировки карты напрямую из MOEX ISS")
	publicQuotes := f.String("public-quotes-from", "", "адрес локального публичного обзора для котировок")
	data := f.String("data", "", "каталог сохранённых отчётов автонастройки")
	research := f.String("research-root", ".", "корень опубликованных отчётов лаборатории")
	if err := f.Parse(args); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("адрес предпросмотра должен быть локальным, например %s", defaultDashboardAddr)
	}
	if f.NArg() != 0 || (*aiConfig == "" && !*publicHistory && !*publicMarket) {
		return fmt.Errorf("укажите --ai-config с копией архива или источник MOEX (--public-history, --public-market)")
	}
	if *publicMarket && *publicQuotes != "" {
		return fmt.Errorf("выберите один источник котировок для карты: --public-market или --public-quotes-from")
	}
	quoteFeed, err := newDashboardQuoteFeed(*publicQuotes)
	if err != nil {
		return err
	}
	stocks, err := loadStocks(*stocksPath)
	if err != nil {
		return err
	}
	var source CandleSource
	var ai *aistrat.AIStrategy
	if *aiConfig != "" {
		cfg, err := aistrat.Load(*aiConfig)
		if err != nil {
			return err
		}
		raw := filepath.Join(cfg.BaseDir(), "raw")
		if info, err := os.Stat(raw); err != nil || !info.IsDir() {
			return fmt.Errorf("в копии архива отсутствует каталог raw")
		}
		source = &rawSource{root: raw}
		ai, err = aistrat.LoadAIStrategyArchive(ctx, cfg, func(message string) { log.Print(message) })
		if err != nil {
			log.Printf("[dashboard-preview] модели доступны частично: %v", err)
		}
	}
	history := 5
	if *publicMarket {
		market := moex.NewResilient(20*time.Second, datacenter.RetryOpts{Attempts: 1}, 10)
		market.EnableRuntimeCandleHistory()
		source = market
		history = 2
	}
	d := newDashboard(stocks, source, strategy.NewSet(strategy.SetConfig{}),
		NewBrokerPortfolio(""), nil, nil, nil, "", 60, 5, history, 0, 0, 0, false, true, 0, 0, *addr)
	d.preview = true
	d.previewPublicMarket = *publicMarket
	d.previewQuoteFeed = quoteFeed
	if *publicMarket {
		d.marketMap.client = moex.New(marketMapRequestTimeout)
	}
	if *publicHistory || *publicMarket {
		d.SetHistoryClient(moex.New(20 * time.Second))
		d.previewPublicHistory = true
	}
	d.SetAI(ai)
	d.setResearchRoot(*research)
	d.SetTune(nil, *data, tune.Bases{})
	if *ai2File != "" {
		d.SetAI2(NewAI2(*ai2File, 0))
	}
	return runWeb(ctx, d, nil)
}
