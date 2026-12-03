package candlevolume

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

var at = time.Date(2024, 2, 5, 7, 0, 0, 0, time.UTC)

type fixtureSource struct {
	bars  []moex.Candle
	err   error
	live  atomic.Bool
	calls atomic.Int32
}

func (s *fixtureSource) Live() bool { return s.live.Load() }
func (s *fixtureSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	s.calls.Add(1)
	return s.bars, s.err
}

func bars() []moex.Candle {
	return []moex.Candle{
		{Begin: at, Open: 100, High: 102, Low: 99, Close: 101, Volume: 5, VolumeUnit: moex.VolumeLots},
		{Begin: at.Add(time.Minute), Open: 101, High: 103, Low: 100, Close: 102, Volume: 7, VolumeUnit: moex.VolumeLots},
	}
}

func metadata(t *testing.T, lot int, from, until, known time.Time) *marketmeta.Snapshot {
	t.Helper()
	raw, err := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: lot, Tick: "0.01", KnownAt: known, EffectiveFrom: from, EffectiveUntil: until})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := marketmeta.Declared(raw, at.Add(90*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func baseMetadata(t *testing.T) []*marketmeta.Snapshot {
	return []*marketmeta.Snapshot{metadata(t, 10, at, at.Add(time.Hour), at.Add(-time.Hour))}
}

func setup(t *testing.T, source *fixtureSource, meta []*marketmeta.Snapshot, sink Recorder) *Adapter {
	t.Helper()
	if sink == nil {
		sink = func(_ context.Context, raw []byte) (string, error) { return hash(raw), nil }
	}
	a, err := NewSandbox(source, strings.Repeat("c", 64), meta, sink)
	if err != nil {
		t.Fatal(err)
	}
	a.clock = func() time.Time { return at.Add(2 * time.Minute) }
	return a
}

func fetch(a *Adapter) ([]moex.Candle, error) {
	return a.Candles(context.Background(), "A", 1, at, at.Add(2*time.Minute))
}

func TestSandboxVolumeHandConversionAndOwnedReceipt(t *testing.T) {
	source := &fixtureSource{bars: bars()}
	original := append([]moex.Candle(nil), source.bars...)
	meta := []*marketmeta.Snapshot{metadata(t, 10, at, at.Add(time.Minute), at.Add(-time.Hour)), metadata(t, 100, at.Add(time.Minute), at.Add(time.Hour), at.Add(-time.Hour))}
	var receipt []byte
	a := setup(t, source, meta, func(_ context.Context, raw []byte) (string, error) {
		receipt = append([]byte(nil), raw...)
		return hash(raw), nil
	})
	meta[0] = nil // Constructor owns its captured metadata, not the caller's slice.
	got, err := fetch(a)
	if err != nil || len(got) != 2 || got[0].Volume != 50 || got[1].Volume != 700 || moex.ShareVolumeIssue(got) != "" {
		t.Fatal(got, err)
	}
	if !reflect.DeepEqual(source.bars, original) {
		t.Fatal("original lot observations changed")
	}
	var r Receipt
	if json.Unmarshal(receipt, &r) != nil || r.Status != "NORMALIZED" || r.Original[0].Volume != 5 || r.Original[1].Volume != 7 || r.Original[0].VolumeUnit != moex.VolumeLots || len(r.Metadata) != 2 || r.Normalization == nil || r.Normalization.ConvertedRows != 2 {
		t.Fatal(string(receipt))
	}
	if r.Environment != "SANDBOX" || r.CodeID != strings.Repeat("c", 64) || r.SourceIndependentlyAttested || r.EconomicsValidated || r.ExecutionAuthorized || r.LiveAuthorized {
		t.Fatal("invented authority", r)
	}
	got[0].Volume = 999
	if r.Canonical[0].Volume != 50 || r.Normalization.Segments[0].Lot != 10 || !reflect.DeepEqual(source.bars, original) {
		t.Fatal("caller mutated evidence")
	}
}

func TestSandboxVolumeRefusesLiveAndInvalidConfigurationBeforeFetch(t *testing.T) {
	live := &fixtureSource{bars: bars()}
	live.live.Store(true)
	var absent *fixtureSource
	for _, tc := range []struct {
		name   string
		source Source
		code   string
		record Recorder
		meta   []*marketmeta.Snapshot
	}{
		{"live", live, strings.Repeat("c", 64), func(_ context.Context, b []byte) (string, error) { return hash(b), nil }, nil},
		{"nil", nil, strings.Repeat("c", 64), func(_ context.Context, b []byte) (string, error) { return hash(b), nil }, nil},
		{"typed-nil", absent, strings.Repeat("c", 64), func(_ context.Context, b []byte) (string, error) { return hash(b), nil }, nil},
		{"no-code", &fixtureSource{}, "", func(_ context.Context, b []byte) (string, error) { return hash(b), nil }, nil},
		{"no-recorder", &fixtureSource{}, strings.Repeat("c", 64), nil, nil},
		{"nil-metadata", &fixtureSource{}, strings.Repeat("c", 64), func(_ context.Context, b []byte) (string, error) { return hash(b), nil }, []*marketmeta.Snapshot{nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := NewSandbox(tc.source, tc.code, tc.meta, tc.record); err == nil || got != nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	if live.calls.Load() != 0 {
		t.Fatal("LIVE source called")
	}
	a := setup(t, &fixtureSource{bars: bars()}, baseMetadata(t), nil)
	a.source.(*fixtureSource).live.Store(true)
	if got, err := fetch(a); err == nil || got != nil || a.source.(*fixtureSource).calls.Load() != 0 {
		t.Fatal("environment change bypassed gate")
	}
}

func TestSandboxVolumeMetadataRejectionIsAtomicAndRecorded(t *testing.T) {
	current, err := marketmeta.Current([]byte(`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",10,0.01]]}}`), "A", at.Add(-time.Hour), at.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	futureRaw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)})
	futureCapture, err := marketmeta.Declared(futureRaw, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		meta []*marketmeta.Snapshot
	}{
		{"missing", nil}, {"current", []*marketmeta.Snapshot{current}},
		{"future-capture", []*marketmeta.Snapshot{futureCapture}},
		{"future", []*marketmeta.Snapshot{metadata(t, 10, at, at.Add(time.Hour), at.Add(time.Second))}},
		{"later-gap", []*marketmeta.Snapshot{metadata(t, 10, at, at.Add(time.Minute), at.Add(-time.Hour))}},
		{"ambiguous", []*marketmeta.Snapshot{metadata(t, 10, at, at.Add(time.Hour), at.Add(-time.Hour)), metadata(t, 100, at, at.Add(time.Hour), at.Add(-time.Hour))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			a := setup(t, &fixtureSource{bars: bars()}, tc.meta, func(_ context.Context, raw []byte) (string, error) {
				calls++
				var r Receipt
				if json.Unmarshal(raw, &r) != nil || r.Status != "REJECTED" || r.Canonical != nil || r.Normalization != nil || len(r.Original) != 2 {
					t.Fatal("rejection lost original observations", string(raw))
				}
				return hash(raw), nil
			})
			got, err := fetch(a)
			failure, ok := err.(*Error)
			if !ok || got != nil || calls != 1 || !identityPattern.MatchString(failure.ReceiptID) {
				t.Fatal("partial/unrecorded output", got, err, calls)
			}
		})
	}
}

func TestSandboxVolumeReceiptFailureCannotReleaseCandles(t *testing.T) {
	for _, name := range []string{"io", "wrong-id", "mutated", "cancel", "deadline"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a := setup(t, &fixtureSource{bars: bars()}, baseMetadata(t), func(_ context.Context, raw []byte) (string, error) {
				switch name {
				case "io":
					return "", errors.New("synthetic persistence failure")
				case "wrong-id":
					return strings.Repeat("a", 64), nil
				case "mutated":
					id := hash(raw)
					raw[0] = '!'
					return id, nil
				case "cancel":
					cancel()
					return hash(raw), nil
				case "deadline":
					return "", context.DeadlineExceeded
				}
				panic("bad fixture")
			})
			got, err := a.Candles(ctx, "A", 1, at, at.Add(2*time.Minute))
			if err == nil || got != nil {
				t.Fatal("receipt failure admitted output", got, err)
			}
			if name == "deadline" {
				var failure *Error
				if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &failure) || failure.Reason != "sandbox_volume_receipt_deadline" {
					t.Fatal("record deadline lost its reason", err)
				}
			}
		})
	}
}

func TestSandboxVolumeSourceBoundsAndMalformedDataFailClosed(t *testing.T) {
	for _, name := range []string{"before", "forming", "duplicate", "unknown-unit", "overflow", "nonfinite", "source-error", "clock-backwards"} {
		t.Run(name, func(t *testing.T) {
			s := &fixtureSource{bars: bars()}
			recorded := 0
			switch name {
			case "before":
				s.bars[0].Begin = at.Add(-time.Minute)
			case "forming":
				s.bars[1].Begin = at.Add(2 * time.Minute)
			case "duplicate":
				s.bars[1].Begin = at
			case "unknown-unit":
				s.bars[1].VolumeUnit = "unknown"
			case "overflow":
				s.bars[1].Volume = int(^uint(0) >> 1)
			case "nonfinite":
				s.bars[1].Open = math.NaN()
			case "source-error":
				s.err = errors.New("synthetic-upstream-secret")
			}
			a := setup(t, s, baseMetadata(t), func(_ context.Context, raw []byte) (string, error) {
				recorded++
				if strings.Contains(string(raw), "synthetic-upstream-secret") {
					t.Fatal("source error leaked")
				}
				return hash(raw), nil
			})
			if name == "clock-backwards" {
				n := 0
				a.clock = func() time.Time { n++; return at.Add(time.Duration(3-n) * time.Minute) }
			}
			if got, err := fetch(a); err == nil || got != nil {
				t.Fatal("unsafe source admitted", got, err)
			}
			if name != "nonfinite" && recorded != 1 {
				t.Fatal("valid JSON rejection not captured", recorded)
			}
		})
	}
}

func TestSandboxVolumeSharesEmptyContextAndConcurrentRequests(t *testing.T) {
	s := &fixtureSource{bars: bars()}
	for i := range s.bars {
		s.bars[i].VolumeUnit = moex.VolumeShares
	}
	var mu sync.Mutex
	records := 0
	a := setup(t, s, nil, func(_ context.Context, raw []byte) (string, error) {
		mu.Lock()
		records++
		mu.Unlock()
		return hash(raw), nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := a.Candles(ctx, "A", 1, at, at.Add(2*time.Minute)); !errors.Is(err, context.Canceled) || got != nil || s.calls.Load() != 0 {
		t.Fatal("cancelled source called")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := fetch(a)
			if err != nil || len(got) != 2 || got[0].Volume != 5 || got[1].Volume != 7 {
				t.Error("share counts multiplied", got, err)
			}
		}()
	}
	wg.Wait()
	if records != 8 {
		t.Fatal(records)
	}
	empty := setup(t, &fixtureSource{}, nil, func(_ context.Context, raw []byte) (string, error) {
		var r Receipt
		json.Unmarshal(raw, &r)
		if r.Status != "EMPTY" || r.Canonical != nil {
			t.Fatal("empty became fabricated observations")
		}
		return hash(raw), nil
	})
	if got, err := fetch(empty); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestSandboxVolumeBatchBindsConcurrentCallToExactReceipt(t *testing.T) {
	s := &fixtureSource{bars: bars()}
	for i := range s.bars {
		s.bars[i].VolumeUnit = moex.VolumeShares
	}
	var mu sync.Mutex
	receipts := map[string]Receipt{}
	a := setup(t, s, nil, func(_ context.Context, raw []byte) (string, error) {
		var r Receipt
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		id := hash(raw)
		mu.Lock()
		receipts[id] = r
		mu.Unlock()
		return id, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ticker := fmt.Sprintf("A%d", i)
			batch, err := a.ReadBatch(context.Background(), ticker, 1, at, at.Add(2*time.Minute))
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			receipt, found := receipts[batch.ReceiptID]
			mu.Unlock()
			if !found || receipt.Ticker != ticker || batch.PolicyID != receipt.PolicyID || batch.CodeID != receipt.CodeID ||
				!batch.ObservedAt.Equal(receipt.ReceivedAt) || !reflect.DeepEqual(batch.Candles, receipt.Canonical) {
				t.Error("concurrent call attached another observation's receipt", ticker, batch.ReceiptID)
			}
		}(i)
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if batch, err := a.ReadBatch(ctx, "A", 1, at, at.Add(2*time.Minute)); err == nil || !reflect.DeepEqual(batch, Batch{}) {
		t.Fatal("failure returned a usable provenance batch", batch, err)
	}
}

func TestSandboxVolumeRecordsUnverifiedCandleVenue(t *testing.T) {
	source := &fixtureSource{err: fmt.Errorf("broker: %w", moex.ErrUnverifiedCandleVenue)}
	var evidence Receipt
	a := setup(t, source, baseMetadata(t), func(_ context.Context, raw []byte) (string, error) {
		return hash(raw), json.Unmarshal(raw, &evidence)
	})
	got, err := fetch(a)
	failure, ok := err.(*Error)
	const reason = "sandbox_volume_exchange_source_unverified"
	if got != nil || !ok || failure.Reason != reason || len(failure.ReceiptID) != 64 ||
		evidence.Status != "REJECTED" || evidence.Reason != reason || evidence.Normalization != nil {
		t.Fatalf("exchange venue refusal lost evidence or released candles: %+v %v", evidence, err)
	}
}
