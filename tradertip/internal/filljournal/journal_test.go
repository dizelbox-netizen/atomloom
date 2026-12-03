package filljournal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func record(n, cumulative int, fee, total float64) Record {
	return Record{Version: 1, Ticker: "SYNTH", Buy: true, Shares: n, Price: 100, Fee: fee, FeeSource: "broker", At: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC), Order: &OrderEvidence{OrderID: "order", Ticker: "SYNTH", Buy: true, RequestedShares: 10, CumulativeShares: cumulative, CumulativeNotional: float64(cumulative) * 100, CumulativeCommission: total}}
}

func writeJournal(t *testing.T, rows ...Record) (string, []byte) {
	t.Helper()
	var data []byte
	for _, row := range rows {
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, append(b, '\n')...)
	}
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestReadNamesExactNativeBytesAndCumulativePartialFills(t *testing.T) {
	path, data := writeJournal(t, record(4, 4, .2, .2), record(6, 10, .3, .5))
	j, err := Read(context.Background(), path)
	h := sha256.Sum256(data)
	o := j.Orders["order"]
	if err != nil || !j.Available || j.SourceBytes != int64(len(data)) || j.SourceSHA256 != hex.EncodeToString(h[:]) || o.CumulativeShares != 10 || o.CumulativeCommission != .5 || o.RecordedDeltas != 2 || !o.CoverageComplete || !o.FeesConfirmed {
		t.Fatalf("incorrect native journal: %+v %v", j, err)
	}
	if o.HasFeeAdjustments {
		t.Fatal("ordinary cumulative fee became a correction")
	}
}

func TestReadThroughSeparatesObservationTimeFromAppendOrder(t *testing.T) {
	a, b, c := record(2, 2, 1, 1), record(3, 5, 1, 2), record(5, 10, 1, 3)
	cutoff := a.At
	b.At, c.At = cutoff.Add(time.Second), cutoff.Add(-time.Second)
	path, raw := writeJournal(t, a, b, c)
	j, err := ReadThrough(context.Background(), path, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	observed := j.OrderObservations["order"]
	if !observed.LatestThrough.Equal(cutoff) || !observed.AfterThrough || j.Orders["order"].CumulativeShares != 10 {
		t.Fatalf("incorrect cutoff observations: %+v", j)
	}
	parsed, err := Parse(context.Background(), raw)
	if err != nil || parsed.SourceSHA256 != j.SourceSHA256 || parsed.OrderObservations != nil {
		t.Fatalf("cutoff changed the journal source: %+v, %v", parsed, err)
	}
}

func TestReadRejectsAmbiguousFieldsInsteadOfTakingLastValue(t *testing.T) {
	path, data := writeJournal(t, record(10, 10, 1, 1))
	for _, raw := range []string{
		strings.Replace(string(data), `"fee":1`, `"fee":999,"fee":1`, 1),
		strings.Replace(string(data), `"fee":1`, `"FEE":999,"fee":1`, 1),
		strings.Replace(string(data), `"order_id":"order"`, `"order_id":"different","order_id":"order"`, 1),
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(context.Background(), path); err == nil {
			t.Fatal("ambiguous native financial record accepted")
		}
	}
}

func TestReadPreservesNegativeHistoricalFeeAsUnresolvedAdjustment(t *testing.T) {
	path, _ := writeJournal(t, record(5, 5, 1, 1), record(5, 10, -.5, .5))
	j, err := Read(context.Background(), path)
	if err != nil || !j.Orders["order"].HasFeeAdjustments || j.Orders["order"].CumulativeCommission != .5 {
		t.Fatal("legacy correction was erased or hidden", j, err)
	}
}

func TestReadMissingEmptyTruncatedAndNonregularAreDistinct(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fills.jsonl")
	j, err := Read(context.Background(), path)
	if err != nil || j.Available {
		t.Fatal("missing journal became observed zero executions")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	j, err = Read(context.Background(), path)
	if err != nil || !j.Available || j.SourceBytes != 0 || j.SourceSHA256 == "" {
		t.Fatal("explicit empty observation not identified")
	}
	good, data := writeJournal(t, record(10, 10, 0, 0))
	if err := os.WriteFile(path, data[:len(data)-1], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(context.Background(), path); err == nil {
		t.Fatal("torn last record accepted")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(context.Background(), link); err == nil {
		t.Fatal("symlink journal followed")
	}
	if _, err := Read(context.Background(), dir); err == nil {
		t.Fatal("directory journal accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Read(ctx, good); err == nil {
		t.Fatal("cancelled read proceeded")
	}
}
