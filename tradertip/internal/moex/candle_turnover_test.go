package moex

import (
	"context"
	"math"
	"reflect"
	"testing"
)

func TestCandleTurnoverSurvivesCaptureAndResample(t *testing.T) {
	c, requests := contractClient(t, func(offset int) (any, error) {
		switch offset {
		case 0:
			return contractPage(append(contractColumns(), "value"),
				[][]any{append(contractRow(0), 1701.25)}), nil
		case 1:
			return contractPage(append([]string{"value"}, contractColumns()...),
				[][]any{append([]any{"1702.75"}, contractRow(1)...)}), nil
		default:
			return contractPage(contractColumns(), [][]any{}), nil
		}
	})
	from, through := contractTimes()
	request := CandleCaptureRequest{Binding: captureHash([]byte("turnover fixture")),
		Ticker: "SBER", Interval: 5, From: from, Through: through}
	limits := CandleLimits{MaxRows: 10, MaxBytes: 1 << 20, MaxRequests: 10}
	ctx, path := context.Background(), t.TempDir()
	capture, err := c.CaptureCandles(ctx, path, request, limits)
	if err != nil {
		t.Fatal(err)
	}
	rows, replay, err := LoadCapturedCandles(ctx, path, request, limits)
	if err != nil || !capture.Complete || replay.SnapshotID != capture.SnapshotID || *requests != 3 ||
		len(rows) != 1 || rows[0].TradedValue != 3404 || rows[0].Volume != 34 {
		t.Fatal("archived monetary turnover lost during replay", rows, replay, *requests, err)
	}
	direct, err := c.Candles(ctx, "SBER", 5, from, through)
	if err != nil || !reflect.DeepEqual(direct, rows) {
		t.Fatal("direct and captured turnover differ", direct, rows, err)
	}
}

func TestCandleOptionalTurnoverDoesNotInventAnObservation(t *testing.T) {
	for _, value := range []any{nil, "NaN", "Inf", "1e999", -1, 0, true} {
		c, _ := contractClient(t, func(offset int) (any, error) {
			if offset == 0 {
				return contractPage(append(contractColumns(), "value"),
					[][]any{append(contractRow(0), value)}), nil
			}
			return contractPage(contractColumns(), [][]any{}), nil
		})
		from, through := contractTimes()
		got, err := c.Candles(context.Background(), "SBER", 1, from, through)
		if err != nil || len(got) != 1 || got[0].Volume != 17 || got[0].TradedValue != 0 {
			t.Fatal("missing or invalid optional value changed OHLCV or created turnover", value, got, err)
		}
	}
}

func TestCandleTurnoverAggregationRequiresCompleteValues(t *testing.T) {
	known := Candle{Volume: 2, TradedValue: 200}
	unknown := Candle{Volume: 1}
	overflow := Candle{Volume: 2, TradedValue: math.MaxFloat64}
	for _, trial := range []struct {
		start, add Candle
		want       float64
	}{
		{known, known, 400},
		{known, Candle{}, 200},
		{Candle{}, known, 200},
		{known, unknown, 0},
		{unknown, known, 0},
		{known, Candle{TradedValue: 1}, 0},
		{known, Candle{Volume: 1, TradedValue: math.NaN()}, 0},
		{known, Candle{Volume: 1, TradedValue: 100, VolumeUnit: VolumeLots}, 0},
		{overflow, overflow, 0},
	} {
		result := trial.start
		result.AddVolume(trial.add)
		if result.TradedValue != trial.want {
			t.Fatal("incomplete or incorrect aggregate turnover", trial, result)
		}
	}
}
