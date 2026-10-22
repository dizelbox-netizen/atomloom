package broker

// Файл tinkoff_candles.go — история свечей из API Т-Инвестиций как источник
// рыночных данных (реализация main.CandleSource). Нужен, чтобы при торговле по
// токену индикаторы могли строиться на данных Т-Инвестиций, а не только на
// бесплатном MOEX ISS. Конвертирует свечи SDK в канонический тип moex.Candle.

import (
	"context"
	"fmt"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"tradertip/internal/moex"
)

// Candles возвращает свечи тикера за период [from, till] из истории
// Т-Инвестиций, хронологически, в типах moex.Candle (единый формат индикаторов).
// При длинном периоде запрос идёт окнами: from сдвигается к последней полученной
// свече, пока не наберём все данные за период (аналог пагинации MOEX ISS).
func (t *Tinkoff) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := t.figiFor(ticker)
	if err != nil {
		return nil, err
	}
	interval, max := tinkoffInterval(intervalMinutes)
	if !from.Before(till) {
		return nil, nil
	}

	var out []moex.Candle
	seen := map[int64]bool{}
	winFrom := from
	for winFrom.Before(till) {
		if err := t.waitRateLimit(ctx); err != nil {
			return nil, err
		}
		// Жёсткий дедлайн окна: SDK не даёт per-call context (контекст клиента
		// lifetime), на троттлинге/сетевом зависании вызов висел бесконечно и
		// вгонял цикл в watchdog-убийство (инцидент 16.10.2026 18:19).
		resp, err := sdkCall("свечи "+ticker, func() (*investgo.GetCandlesResponse, error) {
			return t.marketData.GetCandles(info.Figi, interval, winFrom, till,
				pb.GetCandlesRequest_CANDLE_SOURCE_UNSPECIFIED, int32(max))
		})
		if err != nil {
			return nil, fmt.Errorf("tinkoff candles %s: %w", ticker, err)
		}
		if resp == nil || len(resp.GetCandles()) == 0 {
			break // данных за окно больше нет
		}
		last := time.Time{}
		for _, c := range resp.GetCandles() {
			b := c.GetTime().AsTime()
			if seen[b.Unix()] {
				continue // защита от дублей на стыке окон
			}
			seen[b.Unix()] = true
			out = append(out, moex.Candle{
				Open:   quotationToFloat(c.GetOpen()),
				High:   quotationToFloat(c.GetHigh()),
				Low:    quotationToFloat(c.GetLow()),
				Close:  quotationToFloat(c.GetClose()),
				Volume: int(c.GetVolume()),
				Begin:  b,
			})
			if b.After(last) {
				last = b
			}
		}
		if last.IsZero() {
			break
		}
		winFrom = last.Add(time.Nanosecond)
		if len(resp.GetCandles()) < max {
			break // страница меньше лимита — все данные за период получены
		}
	}
	return out, nil
}

// tinkoffInterval переводит интервал в минутах в интервал Т-Инвестиций и
// максимальное число свечей, отдаваемых за один запрос (зависит от интервала).
// Незнакомые интервалы (редкие/произвольные) — по часу, безопасный компромисс.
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
	return pb.CandleInterval_CANDLE_INTERVAL_HOUR, 2400
}
