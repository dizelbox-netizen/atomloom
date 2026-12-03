package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

type optimizerArchiveView struct {
	ID           string   `json:"id"`
	From         string   `json:"from"`
	Through      string   `json:"through"`
	CalendarDays int      `json:"calendarDays"`
	Tickers      []string `json:"tickers"`
}

type optimizerArchive struct {
	view      optimizerArchiveView
	market    optimizerMarketInputs
	stocks    []Stock
	configDir string
	store     *researchstore.Store
	profile   []byte
}

func loadOptimizerArchive(root, codeID string, now time.Time) (*optimizerArchive, error) {
	if root == "" {
		return nil, nil
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "registration.json"), 1<<20)
	if err != nil {
		return nil, fmt.Errorf("нет регистрации архива свечей")
	}
	var receipt struct {
		AsOf          time.Time
		CalendarDays  int
		ConfigSHA256  string
		ProfileSHA256 string
		SessionSHA256 string
		SourceSHA256  string
		Files         map[string]struct{ AdmittedSHA256 string }
	}
	if strictjson.Check(raw) != nil || json.Unmarshal(raw, &receipt) != nil || receipt.AsOf.IsZero() || receipt.AsOf.After(now) ||
		receipt.CalendarDays < 20 || receipt.CalendarDays > 3660 {
		return nil, fmt.Errorf("некорректный период архива свечей")
	}
	asOf := receipt.AsOf.In(optMSK)
	if asOf.Hour() != 0 || asOf.Minute() != 0 || asOf.Second() != 0 || asOf.Nanosecond() != 0 {
		return nil, fmt.Errorf("граница архива должна приходиться на полночь МСК")
	}
	stocksPath := filepath.Join(root, "selected-stocks.json")
	stockRaw, err := researchstore.ReadFile(stocksPath, 4<<20)
	if err != nil || researchstore.Hash(stockRaw) != receipt.ConfigSHA256 {
		return nil, fmt.Errorf("список бумаг отличается от зарегистрированного")
	}
	stocks, err := readTuneSimulationStocks(stocksPath)
	if err != nil {
		return nil, err
	}
	tickers := make([]string, len(stocks))
	universe := make(map[string]bool, len(stocks))
	for i, stock := range stocks {
		if !simulationRawTicker(stock.Ticker) || stock.Lot <= 0 {
			return nil, fmt.Errorf("в архиве нужен размер лота для %s", stock.Ticker)
		}
		tickers[i] = stock.Ticker
		universe[stock.Ticker] = true
	}
	first := asOf.AddDate(0, 0, -receipt.CalendarDays)
	checksums := make(map[string]string, len(receipt.Files))
	covered := make(map[string]bool, len(stocks))
	for key, file := range receipt.Files {
		ticker, day, ok := strings.Cut(key, "/")
		at, err := time.ParseInLocation(time.DateOnly, day, optMSK)
		if !ok || !universe[ticker] || err != nil || at.Before(first) || !at.Before(asOf) ||
			!decisionValidHash(file.AdmittedSHA256) {
			return nil, fmt.Errorf("некорректная свечная запись в регистрации архива")
		}
		checksums[key] = file.AdmittedSHA256
		covered[ticker] = true
	}
	if len(covered) != len(stocks) {
		return nil, fmt.Errorf("в регистрации есть бумаги без свечей")
	}
	profilePath := filepath.Join(root, "research-inputs.json")
	profileRaw, err := researchstore.ReadFile(profilePath, 4<<20)
	if err != nil || researchstore.Hash(profileRaw) != receipt.ProfileSHA256 {
		return nil, fmt.Errorf("профиль исполнения отличается от зарегистрированного")
	}
	profile, err := parseBasketResearchDeclaration(profileRaw)
	if err != nil || len(profile.Calendar) == 0 {
		return nil, fmt.Errorf("нужны профиль исполнения и календарь архива")
	}
	for _, ticker := range tickers {
		if len(profile.Metadata[ticker]) == 0 {
			return nil, fmt.Errorf("в архиве нет метаданных %s", ticker)
		}
	}
	sessionPath := filepath.Join(root, "session.json")
	sessionRaw, err := researchstore.ReadFile(sessionPath, 1<<20)
	if err != nil || researchstore.Hash(sessionRaw) != receipt.SessionSHA256 {
		return nil, fmt.Errorf("сессия исследования отличается от зарегистрированной")
	}
	var declared basketSessionRequest
	if err := decodeOptimizerRun(sessionRaw, &declared); err != nil || declared.Store != "registry" ||
		declared.CodeID != receipt.SourceSHA256 || codeID != "" && declared.CodeID != codeID {
		return nil, fmt.Errorf("архивная сессия не соответствует сборке или каталогу реестра")
	}
	var session basketSessionSettings
	if err := session.Set(sessionPath); err != nil {
		return nil, fmt.Errorf("не удалось открыть реестр архива: %w", err)
	}
	view := optimizerArchiveView{ID: researchstore.Hash(raw), From: first.Format(time.DateOnly),
		Through: asOf.AddDate(0, 0, -1).Format(time.DateOnly), CalendarDays: receipt.CalendarDays, Tickers: tickers}
	return &optimizerArchive{view: view, market: optimizerMarketInputs{rawDir: filepath.Join(root, "selected-bars"), asOf: asOf, checksums: checksums},
		stocks: stocks, configDir: filepath.Join(root, "result-data"), store: session.Snapshot(), profile: profileRaw}, nil
}

func (d *dashboard) optimizerConfigDir() string {
	if d.optArchive != nil {
		return d.optArchive.configDir
	}
	return d.tuneDataDir
}

func (d *dashboard) requireOptimizerResearch() error {
	if d != nil && d.optArchiveIssue != "" {
		return fmt.Errorf("архивный подбор недоступен: %s", d.optArchiveIssue)
	}
	if d != nil && d.optArchive != nil {
		return nil
	}
	return requireBasketResearchDeclaration()
}

type optimizerArchiveKey struct{}

func optimizerArchiveFrom(ctx context.Context) *optimizerArchive {
	if ctx == nil {
		return nil
	}
	archive, _ := ctx.Value(optimizerArchiveKey{}).(*optimizerArchive)
	return archive
}

func optimizerBasketRun(ctx context.Context) optBasketRunner {
	archive := optimizerArchiveFrom(ctx)
	if archive == nil {
		return runBasketExperiment
	}
	return func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		return runBasketRegisteredSession(archive.store, archive.profile, ind, stocks, p)
	}
}

func optimizerDiagnostics(ctx context.Context, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) (*backtest.DiagReport, []backtest.DiagPoint) {
	if archive := optimizerArchiveFrom(ctx); archive != nil {
		return diagnoseDeclaredBasketResearch(archive.store, archive.profile, ind, stocks, p, 30)
	}
	return diagnoseFullBasketResearch(ind, stocks, p, 30)
}
