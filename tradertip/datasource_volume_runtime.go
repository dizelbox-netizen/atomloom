package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/candlevolume"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
	"tradertip/internal/trades"
)

type runtimeVolumeMetadata struct{ Path, SHA256 string }

const entrySourceCandleReadDeadline = "entry_source_candle_read_deadline"

type runtimeVolumeConfiguration struct {
	Schema, Environment, CodeID, Directory string
	DailyTQBRDirectory                     string
	DailyJournal                           bool
	Limits                                 candlevolume.StoreLimits
	Metadata                               []runtimeVolumeMetadata
}

type sandboxExchangeVolumeSource struct{ *broker.Tinkoff }

func (s sandboxExchangeVolumeSource) Candles(ctx context.Context, ticker string, minutes int, from, through time.Time) ([]moex.Candle, error) {
	return s.ExchangeCandles(ctx, ticker, minutes, from, through)
}

// Keep long lookbacks on MOEX. The engine's intraday signal and M15 breakout
// confirmation use closed exchange candles with the corresponding receipts.
type sandboxTradingCandles struct {
	intraday CandleSource
	history  CandleSource
	interval int
}

type sandboxCandleBatchReader interface {
	ReadBatch(context.Context, string, int, time.Time, time.Time) (candlevolume.Batch, error)
}

func (s *sandboxTradingCandles) forInterval(minutes int) CandleSource {
	if minutes == 5 || minutes == 15 || minutes == 1 && s.interval == 1 {
		return s.intraday
	}
	return s.history
}

func (s *sandboxTradingCandles) Candles(ctx context.Context, ticker string, minutes int, from, through time.Time) ([]moex.Candle, error) {
	return s.forInterval(minutes).Candles(ctx, ticker, minutes, from, through)
}

func candleSourceForInterval(source CandleSource, minutes int) CandleSource {
	if split, ok := source.(*sandboxTradingCandles); ok {
		return split.forInterval(minutes)
	}
	return source
}

// With MOEX as the ordinary source, an explicit Sandbox volume policy can
// supply the engine's intraday observations without moving chart/AI reads or
// requiring lots for hundreds of days of higher-timeframe history.
func configureRuntimeCandleSources(ctx context.Context, source, sandbox CandleSource, policy string, trade bool, interval int) (CandleSource, CandleSource, func(), error) {
	if _, public := source.(*moex.Client); public && policy != "" {
		if !trade || interval != 1 && interval != 5 {
			return nil, nil, func() {}, fmt.Errorf("свечи Sandbox с историей MOEX требуют торговый режим и интервал 1 или 5 минут")
		}
		verified, close, err := configureRuntimeCandleVolume(ctx, sandbox, policy, true)
		if err != nil {
			return nil, nil, close, err
		}
		return source, &sandboxTradingCandles{intraday: verified, history: source, interval: interval}, close, nil
	}
	configured, close, err := configureRuntimeCandleVolume(ctx, source, policy, false)
	return configured, configured, close, err
}

func runtimeVolumeRelative(root, name string) (string, error) {
	if name == "" || filepath.IsAbs(name) || filepath.Clean(name) != name {
		return "", fmt.Errorf("sandbox volume configuration path invalid")
	}
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return "", fmt.Errorf("sandbox volume configuration path restricted")
		}
	}
	return filepath.Join(root, name), nil
}

func loadRuntimeVolumeConfiguration(path string) (runtimeVolumeConfiguration, error) {
	raw, err := researchstore.ReadFile(path, 1<<20)
	if err != nil {
		return runtimeVolumeConfiguration{}, fmt.Errorf("конфигурация объёмов недоступна или небезопасна")
	}
	var config runtimeVolumeConfiguration
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if strictjson.Check(raw) != nil || d.Decode(&config) != nil || config.Schema != "sandbox-candle-volume-configuration-v1" || config.Environment != "SANDBOX" || len(config.Metadata) > 256 || config.Limits.MaxBytes <= 0 || config.Limits.MaxRecords <= 0 || config.Limits.CacheBytes <= 0 || config.Limits.CacheBytes > 256<<20 {
		return runtimeVolumeConfiguration{}, fmt.Errorf("неверная конфигурация объёмов Sandbox")
	}
	return config, nil
}

// An absent configuration keeps the existing source and fail-closed unit
// checks. A declaration file never arms LIVE or changes any risk limits.
func configureRuntimeCandleVolume(ctx context.Context, source CandleSource, path string, allowDailyTQBR bool) (CandleSource, func(), error) {
	noop := func() {}
	if path == "" {
		return source, noop, nil
	}
	native, ok := source.(candlevolume.Source)
	if !ok || !decisionNonNil(native) {
		return nil, noop, fmt.Errorf("нормализация объёмов требует источник Sandbox с проверяемым режимом")
	}
	// Check actual connection state before reading files or creating a store.
	if native.Live() {
		return nil, noop, fmt.Errorf("исследовательские периоды лотов разрешены только в Sandbox")
	}
	if source, ok := native.(*broker.Tinkoff); ok {
		native = sandboxExchangeVolumeSource{source}
	}
	config, err := loadRuntimeVolumeConfiguration(path)
	if err != nil {
		return nil, noop, err
	}
	if config.DailyTQBRDirectory != "" && (!allowDailyTQBR || len(config.Metadata) != 0) {
		return nil, noop, fmt.Errorf("автоматические справочники TQBR требуют свечи Sandbox с историей MOEX и пустое поле Metadata")
	}
	root := filepath.Dir(path)
	directory, err := runtimeVolumeRelative(root, config.Directory)
	if err != nil {
		return nil, noop, err
	}
	var metadata []*marketmeta.Snapshot
	total := 0
	for _, ref := range config.Metadata {
		name, err := runtimeVolumeRelative(root, ref.Path)
		if err != nil {
			return nil, noop, err
		}
		data, err := researchstore.ReadFile(name, marketmeta.MaxArtifactBytes)
		if err != nil || researchstore.Hash(data) != ref.SHA256 {
			return nil, noop, fmt.Errorf("метаданные объёма недоступны или SHA отличается")
		}
		total += len(data)
		if total > candlevolume.MaxReceiptBytes {
			return nil, noop, fmt.Errorf("превышен объём метаданных")
		}
		snapshot, err := marketmeta.Parse(data)
		if err != nil {
			return nil, noop, fmt.Errorf("метаданные объёма отклонены")
		}
		metadata = append(metadata, snapshot)
	}
	var store interface {
		Record(context.Context, []byte) (string, error)
		Close() error
	}
	// Validate and freeze the entire policy before the first storage mutation.
	record := func(ctx context.Context, raw []byte) (string, error) {
		if store == nil {
			return "", fmt.Errorf("volume recorder unavailable")
		}
		return store.Record(ctx, raw)
	}
	var adapter CandleSource
	if config.DailyTQBRDirectory == "" {
		adapter, err = candlevolume.NewSandbox(native, config.CodeID, metadata, record)
	} else {
		lotDirectory, pathErr := runtimeVolumeRelative(root, config.DailyTQBRDirectory)
		if pathErr != nil {
			return nil, noop, pathErr
		}
		if lotDirectory == directory || strings.HasPrefix(lotDirectory, directory+string(filepath.Separator)) {
			return nil, noop, fmt.Errorf("справочники TQBR должны храниться отдельно от журнала квитанций")
		}
		adapter, err = candlevolume.NewDailyTQBRSandbox(native, config.CodeID, lotDirectory, nil, record)
	}
	if err != nil {
		return nil, noop, fmt.Errorf("источник или политика объёмов Sandbox отклонены")
	}
	if config.DailyJournal {
		store, err = candlevolume.OpenDailyStore(ctx, directory, config.Limits)
	} else {
		store, err = candlevolume.OpenStore(ctx, directory, config.Limits)
	}
	if err != nil {
		return nil, noop, fmt.Errorf("хранилище квитанций Sandbox недоступно или требует проверки")
	}
	return adapter, func() { _ = store.Close() }, nil
}

func readCandlesWithVolumeReceipt(ctx context.Context, source CandleSource, ticker string, minutes int, from, through time.Time) ([]moex.Candle, string, error) {
	observation, id, err := readCandleObservation(ctx, source, ticker, minutes, from, through)
	return observation.Candles, id, err
}

// The receipt carries its original timestamp through durable recording.
// Finishing a journal write later does not make the market observation newer.
func readCandleObservation(ctx context.Context, source CandleSource, ticker string, minutes int, from, through time.Time) (moex.CandleObservation, string, error) {
	source = candleSourceForInterval(source, minutes)
	if observed, ok := source.(sandboxCandleBatchReader); ok {
		batch, err := observed.ReadBatch(ctx, ticker, minutes, from, through)
		if err != nil {
			if failure, ok := err.(*candlevolume.Error); ok {
				return moex.CandleObservation{}, failure.ReceiptID, err
			}
			return moex.CandleObservation{}, "", err
		}
		if batch.Schema != "sandbox-candle-volume-batch-v1" || batch.Environment != "SANDBOX" || !decisionValidHash(batch.ReceiptID) ||
			!decisionValidHash(batch.CodeID) || !decisionValidHash(batch.PolicyID) || batch.ObservedAt.IsZero() ||
			moex.ShareVolumeIssue(batch.Candles) != "" {
			return moex.CandleObservation{}, "", fmt.Errorf("sandbox_volume_batch_identity_invalid")
		}
		return moex.CandleObservation{Candles: batch.Candles, ObservedAt: batch.ObservedAt}, batch.ReceiptID, nil
	}
	if source == nil {
		return moex.CandleObservation{}, "", fmt.Errorf("candle source unavailable")
	}
	bars, err := source.Candles(ctx, ticker, minutes, from, through)
	return moex.CandleObservation{Candles: bars, ObservedAt: time.Now()}, "", err
}

func readQuoteCandles(ctx context.Context, source CandleSource, ticker string, minutes int, from, through time.Time) (moex.CandleObservation, string, error) {
	source = candleSourceForInterval(source, minutes)
	if client, ok := source.(*moex.Client); ok && client != nil {
		observation, err := client.ObservedCandles(ctx, ticker, minutes, from, through, trades.EntrySignalTTL)
		return observation, "", err
	}
	return readCandleObservation(ctx, source, ticker, minutes, from, through)
}

func candleReadPriceIssue(err error) string {
	if errors.Is(err, moex.ErrCandleResponseRegressed) {
		return "entry_source_response_regressed"
	}
	var failure *candlevolume.Error
	if errors.As(err, &failure) {
		switch failure.Reason {
		case "sandbox_volume_exchange_source_unverified":
			return "entry_source_exchange_unverified"
		case "volume_causal_lot_period_unavailable", "volume_lot_period_ambiguous", "sandbox_volume_metadata_not_captured_at_request":
			return "entry_source_lot_unconfirmed"
		case "sandbox_volume_receipt_unavailable":
			return "entry_source_volume_receipt_unavailable"
		case "sandbox_volume_receipt_deadline":
			return "entry_source_volume_receipt_deadline"
		case "sandbox_volume_receipt_capacity":
			return "entry_source_volume_receipt_capacity"
		case "sandbox_volume_source_failed":
			return "entry_source_sandbox_unavailable"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return entrySourceCandleReadDeadline
	}
	return ""
}
