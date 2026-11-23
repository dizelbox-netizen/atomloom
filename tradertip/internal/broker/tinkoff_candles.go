package broker

// Файл tinkoff_candles.go — история свечей из API Т-Инвестиций как источник
// рыночных данных (реализация main.CandleSource). Нужен, чтобы при торговле по
// токену индикаторы могли строиться на данных Т-Инвестиций, а не только на
// бесплатном MOEX ISS. Конвертирует свечи SDK в канонический тип moex.Candle.

import (
	"context"
	"fmt"
	"sort"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"tradertip/internal/moex"
)

// Candles возвращает завершённые свечи в хронологическом порядке. Конец
// интервала не может быть позже till или начала запроса. История запрашивается
// ограниченными UTC-окнами; пустое окно не означает конец всей истории.
// Volume сохраняет единицы SDK (лоты). Для сопоставления с объёмом MOEX нужны
// исторические размеры лота; текущий справочник не заменяет эти сведения.
func (t *Tinkoff) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	return t.readCandles(ctx, ticker, intervalMinutes, from, till, false)
}

// ExchangeCandles requests exchange-only history and checks every returned
// venue. The API accepts the source filter without an explicit candle limit.
func (t *Tinkoff) ExchangeCandles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	return t.readCandles(ctx, ticker, intervalMinutes, from, till, true)
}

func (t *Tinkoff) readCandles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time, exchangeOnly bool) ([]moex.Candle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	interval, max := tinkoffInterval(intervalMinutes)
	if max == 0 {
		return nil, fmt.Errorf("unsupported Tinkoff candle interval: %d minutes", intervalMinutes)
	}
	if from.IsZero() || till.IsZero() || till.Before(from) || timestamppb.New(from).CheckValid() != nil || timestamppb.New(till).CheckValid() != nil {
		return nil, fmt.Errorf("invalid Tinkoff candle period")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if exchangeOnly && intervalMinutes < 1440 {
		// The SDK rounds a mid-interval from down. Ask for the first
		// complete interval within the caller's requested window instead.
		step := time.Duration(intervalMinutes) * time.Minute
		if begin := from.Truncate(step); begin.Before(from) {
			from = begin.Add(step)
		}
		if from.After(till) {
			return nil, nil
		}
	}
	if from.Equal(till) {
		return nil, nil
	}
	if t == nil || t.reads.candles == nil {
		return nil, fmt.Errorf("candle service unavailable")
	}
	// Freeze the observation boundary before any reference or historical RPC.
	observedAt := time.Now().UTC()
	if till.Before(observedAt) {
		observedAt = till
	}
	info, err := t.instrumentInfoContext(ctx, ticker, false, false)
	if err != nil {
		return nil, err
	}

	var out []moex.Candle
	seen := map[int64]moex.Candle{}
	winFrom := from.UTC()
	for winFrom.Before(till) {
		winTill := tinkoffCandleWindowEnd(winFrom, intervalMinutes)
		if till.Before(winTill) {
			winTill = till.UTC()
		}
		// The caller's remaining deadline also covers the limiter and actual RPC.
		source := pb.GetCandlesRequest_CANDLE_SOURCE_UNSPECIFIED
		limit := int32(max)
		countLimit := &limit
		if exchangeOnly {
			source, countLimit = pb.GetCandlesRequest_CANDLE_SOURCE_EXCHANGE, nil
		}
		resp, err := brokerMarketRead(t, ctx, func(ctx context.Context) (*pb.GetCandlesResponse, error) {
			return t.reads.candles(ctx, &pb.GetCandlesRequest{InstrumentId: &info.Figi, Interval: interval, From: timestamppb.New(winFrom), To: timestamppb.New(winTill), CandleSourceType: &source, Limit: countLimit})
		})
		if err != nil {
			return nil, fmt.Errorf("tinkoff candles %s: %w", ticker, err)
		}
		if resp == nil || len(resp.Candles) > max {
			return nil, fmt.Errorf("tinkoff candles %s: missing or oversized response", ticker)
		}
		for _, c := range resp.GetCandles() {
			if c == nil || c.Time == nil || c.Time.CheckValid() != nil {
				return nil, fmt.Errorf("tinkoff candles %s: missing candle or invalid timestamp", ticker)
			}
			b := c.Time.AsTime()
			if b.Second() != 0 || b.Nanosecond() != 0 || b.Before(winFrom) || b.After(winTill) {
				return nil, fmt.Errorf("tinkoff candles %s: timestamp outside requested window or minute grid", ticker)
			}
			if !c.IsComplete || b.Add(time.Duration(intervalMinutes)*time.Minute).After(observedAt) {
				continue
			}
			if exchangeOnly && c.GetCandleSource() != pb.CandleSource_CANDLE_SOURCE_EXCHANGE {
				return nil, fmt.Errorf("tinkoff candles %s: %w", ticker, moex.ErrUnverifiedCandleVenue)
			}
			if !healthQuotation(c.Open) || !healthQuotation(c.High) || !healthQuotation(c.Low) || !healthQuotation(c.Close) || c.Volume < 0 || uint64(c.Volume) > uint64(^uint(0)>>1) {
				return nil, fmt.Errorf("tinkoff candles %s: invalid OHLC or volume", ticker)
			}
			bar := moex.Candle{
				Open:       quotationToFloat(c.GetOpen()),
				High:       quotationToFloat(c.GetHigh()),
				Low:        quotationToFloat(c.GetLow()),
				Close:      quotationToFloat(c.GetClose()),
				Volume:     int(c.GetVolume()),
				Begin:      b,
				VolumeUnit: moex.VolumeLots,
			}
			if bar.Low > bar.Open || bar.Low > bar.Close || bar.High < bar.Open || bar.High < bar.Close || bar.High < bar.Low {
				return nil, fmt.Errorf("tinkoff candles %s: inconsistent OHLC bounds", ticker)
			}
			if previous, ok := seen[b.Unix()]; ok {
				if previous != bar {
					return nil, fmt.Errorf("tinkoff candles %s: conflicting duplicate timestamp", ticker)
				}
				continue
			}
			seen[b.Unix()] = bar
			out = append(out, bar)
		}
		// Documented windows contain fewer possible interval starts than Limit.
		// No candle-count pagination or short-page termination is needed. Their
		// shared boundary is deliberately overlapped and checked for conflicts.
		winFrom = winTill
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Begin.Before(out[j].Begin) })
	return out, nil
}

// UTC calendar periods follow CandleInterval in the pinned v1.40.1 SDK.
// Even inclusive endpoints fit within the corresponding maximum candle count.
func tinkoffCandleWindowEnd(from time.Time, minutes int) time.Time {
	switch minutes {
	case 1, 2, 3:
		return from.AddDate(0, 0, 1)
	case 5, 10:
		return from.AddDate(0, 0, 7)
	case 15, 30:
		return from.AddDate(0, 0, 21)
	case 60, 120, 240:
		return from.AddDate(0, 3, 0)
	case 1440:
		return from.AddDate(6, 0, 0)
	}
	return from // Unreachable after supported-interval validation.
}

// tinkoffInterval переводит интервал в минутах в интервал Т-Инвестиций и
// максимальное число свечей, отдаваемых за один запрос (зависит от интервала).
// Незнакомый интервал не подменяется: нулевой лимит требует отказа до RPC.
func tinkoffInterval(minutes int) (pb.CandleInterval, int) {
	switch minutes {
	case 1:
		return pb.CandleInterval_CANDLE_INTERVAL_1_MIN, 2400
	case 2:
		return pb.CandleInterval_CANDLE_INTERVAL_2_MIN, 1200
	case 3:
		return pb.CandleInterval_CANDLE_INTERVAL_3_MIN, 750
	case 5:
		return pb.CandleInterval_CANDLE_INTERVAL_5_MIN, 2400
	case 10:
		return pb.CandleInterval_CANDLE_INTERVAL_10_MIN, 1200
	case 15:
		return pb.CandleInterval_CANDLE_INTERVAL_15_MIN, 2400
	case 30:
		return pb.CandleInterval_CANDLE_INTERVAL_30_MIN, 1200
	case 60:
		return pb.CandleInterval_CANDLE_INTERVAL_HOUR, 2400
	case 120:
		return pb.CandleInterval_CANDLE_INTERVAL_2_HOUR, 2400
	case 240:
		return pb.CandleInterval_CANDLE_INTERVAL_4_HOUR, 700
	case 1440:
		return pb.CandleInterval_CANDLE_INTERVAL_DAY, 2400
	}
	return pb.CandleInterval_CANDLE_INTERVAL_UNSPECIFIED, 0
}
