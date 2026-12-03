package broker

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"tradertip/internal/moex"
)

// All prices, symbols and volumes here are synthetic protocol fixtures.
func contractCandle(at time.Time) *pb.HistoricCandle {
	return &pb.HistoricCandle{Time: timestamppb.New(at), Open: &pb.Quotation{Units: 100},
		High: &pb.Quotation{Units: 102}, Low: &pb.Quotation{Units: 99}, Close: &pb.Quotation{Units: 101},
		Volume: 7, IsComplete: true}
}

func contractCandleBroker(t *testing.T, candles []*pb.HistoricCandle) *Tinkoff {
	t.Helper()
	b, _ := contextBroker(t, true)
	b.reads.candles = func(context.Context, *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
		return &pb.GetCandlesResponse{Candles: candles}, nil
	}
	return b
}

func TestTinkoffCandleContractUnsupportedInterval(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, minutes := range []int{-1, 0, 7, 90} {
		b, _ := nativeReferenceBroker(t)
		reads := 0
		b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
			reads++
			return referenceShare("test", "A", 1), nil
		}
		b.reads.candles = func(context.Context, *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
			reads++
			return &pb.GetCandlesResponse{}, nil
		}
		if rows, err := b.Candles(context.Background(), "A", minutes, at, at.Add(time.Hour)); err == nil || rows != nil || reads != 0 {
			t.Errorf("interval %d silently substituted or read remotely: rows=%v reads=%d err=%v", minutes, rows, reads, err)
		}
	}
}

func TestTinkoffCandleContractMalformedResponse(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, scenario := range []string{"nil-response", "nil-member", "nil-time", "invalid-time", "fractional-minute", "nil-open", "bad-nano", "bad-sign", "zero-price", "high-below-close", "low-above-open", "negative-volume", "before-window", "after-window"} {
		t.Run(scenario, func(t *testing.T) {
			c := contractCandle(at)
			switch scenario {
			case "nil-member":
				c = nil
			case "nil-time":
				c.Time = nil
			case "invalid-time":
				c.Time = &timestamppb.Timestamp{Seconds: 253402300800}
			case "fractional-minute":
				c.Time = timestamppb.New(at.Add(time.Second))
			case "nil-open":
				c.Open = nil
			case "bad-nano":
				c.Open.Nano = 1_000_000_000
			case "bad-sign":
				c.Open.Nano = -1
			case "zero-price":
				c.Low.Units = 0
			case "high-below-close":
				c.High.Units = 100
			case "low-above-open":
				c.Low.Units = 101
			case "negative-volume":
				c.Volume = -1
			case "before-window":
				c.Time = timestamppb.New(at.Add(-time.Minute))
			case "after-window":
				c.Time = timestamppb.New(at.Add(2 * time.Hour))
			}
			b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at), c})
			if scenario == "nil-response" {
				b.reads.candles = func(context.Context, *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) { return nil, nil }
			}
			if rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(time.Hour)); err == nil || rows != nil {
				t.Fatalf("invalid protocol response became usable data: rows=%v err=%v", rows, err)
			}
		})
	}
}

func TestTinkoffCandleContractClosedAsOf(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	incomplete := contractCandle(at.Add(time.Minute))
	incomplete.IsComplete = false
	b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at), incomplete, contractCandle(at.Add(2 * time.Minute))})
	rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(150*time.Second))
	if err != nil || len(rows) != 1 || !rows[0].Begin.Equal(at) {
		t.Fatalf("unfinished or not-yet-observable interval entered indicators: rows=%v err=%v", rows, err)
	}
}

func TestTinkoffCandleContractOrderingAndDuplicates(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	t.Run("sorted-identical-deduplicated", func(t *testing.T) {
		b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at.Add(time.Minute)), contractCandle(at), contractCandle(at)})
		rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(time.Hour))
		if err != nil || len(rows) != 2 || !rows[0].Begin.Equal(at) || !rows[1].Begin.Equal(at.Add(time.Minute)) {
			t.Fatalf("not chronological unique candles: %v %v", rows, err)
		}
	})
	t.Run("conflicting-values-refused", func(t *testing.T) {
		conflict := contractCandle(at)
		conflict.Volume++
		b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at), conflict})
		if rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(time.Hour)); err == nil || rows != nil {
			t.Fatal("conflicting duplicate silently discarded", rows, err)
		}
	})
}

func TestTinkoffCandleContractCrossesEmptyAndShortWindows(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	b, _ := contextBroker(t, true)
	calls := 0
	b.reads.candles = func(ctx context.Context, r *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("RPC lacks deadline")
		}
		if r.To.AsTime().Sub(r.From.AsTime()) > 24*time.Hour || r.GetInstrumentId() != "test" || r.GetInterval() != pb.CandleInterval_CANDLE_INTERVAL_1_MIN || r.GetLimit() != 2400 {
			t.Error("wrong native request contract", r)
		}
		if calls == 1 {
			return &pb.GetCandlesResponse{}, nil
		}
		return &pb.GetCandlesResponse{Candles: []*pb.HistoricCandle{contractCandle(r.From.AsTime())}}, nil
	}
	rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(72*time.Hour))
	if err != nil || calls != 3 || len(rows) != 2 || !rows[0].Begin.Equal(at.Add(24*time.Hour)) || !rows[1].Begin.Equal(at.Add(48*time.Hour)) {
		t.Fatalf("empty or short window truncated later sessions: rows=%v calls=%d err=%v", rows, calls, err)
	}
}

func TestTinkoffCandleContractSDKWindows(t *testing.T) {
	at := time.Date(2000, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		minutes, days, months, years int
	}{
		{1, 1, 0, 0}, {2, 1, 0, 0}, {3, 1, 0, 0},
		{5, 7, 0, 0}, {10, 7, 0, 0}, {15, 21, 0, 0}, {30, 21, 0, 0},
		{60, 0, 3, 0}, {120, 0, 3, 0}, {240, 0, 3, 0}, {1440, 0, 0, 6},
	} {
		b, _ := contextBroker(t, true)
		end := at.AddDate(tc.years, tc.months, tc.days)
		calls := 0
		b.reads.candles = func(_ context.Context, r *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
			calls++
			if calls == 1 && !r.To.AsTime().Equal(end) {
				t.Errorf("%dm window exceeds SDK period: got %v want %v", tc.minutes, r.To.AsTime(), end)
			}
			return &pb.GetCandlesResponse{}, nil
		}
		if _, err := b.Candles(context.Background(), "A", tc.minutes, at, end.Add(time.Minute)); err != nil || calls != 2 {
			t.Errorf("%dm windows missing: calls=%d err=%v", tc.minutes, calls, err)
		}
	}
}

func TestTinkoffCandleContractFailureAtomicAndCancellation(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	t.Run("later-window-error", func(t *testing.T) {
		b, _ := contextBroker(t, true)
		failure := errors.New("synthetic RPC failure")
		calls := 0
		b.reads.candles = func(context.Context, *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
			calls++
			if calls == 1 {
				return &pb.GetCandlesResponse{Candles: []*pb.HistoricCandle{contractCandle(at)}}, nil
			}
			return nil, failure
		}
		rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(48*time.Hour))
		if rows != nil || !errors.Is(err, failure) || calls != 2 {
			t.Fatal("partial history returned after source failure", rows, calls, err)
		}
	})
	t.Run("caller-cancelled", func(t *testing.T) {
		b := contractCandleBroker(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if rows, err := b.Candles(ctx, "A", 1, at, at.Add(time.Hour)); rows != nil || !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled history became data", rows, err)
		}
	})
}

func TestTinkoffCandleContractDoesNotInventHistoricalLot(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at)})
	info := b.figis["A"]
	info.Lot = 100 // Current lot is not point-in-time historical evidence.
	b.figis["A"] = info
	rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(time.Hour))
	if err != nil || len(rows) != 1 || rows[0].Volume != 7 {
		t.Fatal("historical lots reinterpreted using current reference", rows, err)
	}
}

func TestTinkoffExchangeCandlesChecksReturnedVenueBeforeVolumeConversion(t *testing.T) {
	at := time.Date(2026, 11, 19, 13, 40, 0, 0, time.UTC)
	exchange := contractCandle(at)
	exchange.CandleSource = pb.CandleSource_CANDLE_SOURCE_EXCHANGE
	broker := contractCandleBroker(t, nil)
	second := contractCandle(at.Add(5 * time.Minute))
	exchangeOnly := true
	broker.reads.candles = func(_ context.Context, request *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
		if exchangeOnly && (request.GetCandleSourceType() != pb.GetCandlesRequest_CANDLE_SOURCE_EXCHANGE || request.Limit != nil) {
			t.Error("exchange filter must omit the request limit")
		}
		if !exchangeOnly && (request.GetCandleSourceType() != pb.GetCandlesRequest_CANDLE_SOURCE_UNSPECIFIED || request.GetLimit() == 0) {
			t.Error("ordinary reader lost the existing request contract")
		}
		return &pb.GetCandlesResponse{Candles: []*pb.HistoricCandle{exchange, second}}, nil
	}
	for _, venue := range []pb.CandleSource{
		pb.CandleSource_CANDLE_SOURCE_DEALER_WEEKEND,
		pb.CandleSource_CANDLE_SOURCE_UNSPECIFIED,
	} {
		second.CandleSource = venue
		rows, err := broker.ExchangeCandles(context.Background(), "A", 5, at, at.Add(time.Hour))
		if rows != nil || !errors.Is(err, moex.ErrUnverifiedCandleVenue) {
			t.Fatalf("mixed %s batch released exchange volume: %v %v", venue, rows, err)
		}
		exchangeOnly = false
		old, err := broker.Candles(context.Background(), "A", 5, at, at.Add(time.Hour))
		if err != nil || len(old) != 2 {
			t.Fatalf("ordinary candle reader changed behavior: %v %v", old, err)
		}
		exchangeOnly = true
	}
	second.CandleSource = pb.CandleSource_CANDLE_SOURCE_EXCHANGE
	rows, err := broker.ExchangeCandles(context.Background(), "A", 5, at, at.Add(time.Hour))
	if err != nil || len(rows) != 2 || int64(rows[0].Volume) != exchange.Volume || rows[0].VolumeUnit != moex.VolumeLots {
		t.Fatalf("exchange verification changed lots: %v %v", rows, err)
	}
}

func TestTinkoffExchangeCandlesStartAtFirstWholeInterval(t *testing.T) {
	first := time.Date(2024, 2, 5, 12, 5, 0, 0, time.UTC)
	row := contractCandle(first)
	row.CandleSource = pb.CandleSource_CANDLE_SOURCE_EXCHANGE
	client := contractCandleBroker(t, nil)
	calls := 0
	client.reads.candles = func(_ context.Context, req *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
		calls++
		if !req.GetFrom().AsTime().Equal(first) {
			t.Fatalf("request would allow the broker to include a preceding candle: %v", req.GetFrom())
		}
		return &pb.GetCandlesResponse{Candles: []*pb.HistoricCandle{row}}, nil
	}
	from := first.Add(-time.Second)
	if rows, err := client.ExchangeCandles(context.Background(), "A", 5, from, first); err != nil || len(rows) != 0 || calls != 0 {
		t.Fatalf("empty aligned range spent an RPC: %v %v %v", calls, rows, err)
	}
	rows, err := client.ExchangeCandles(context.Background(), "A", 5, from, first.Add(5*time.Minute))
	if err != nil || len(rows) != 1 || calls != 1 || !rows[0].Begin.Equal(first) {
		t.Fatalf("expected exactly the first admitted candle: %v %v", rows, err)
	}
}
