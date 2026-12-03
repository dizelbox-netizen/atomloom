package replay

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validCycleLine(t *testing.T) []byte {
	t.Helper()
	data, err := json.Marshal(CycleSnap{Ts: time.Date(2026, 10, 1, 11, 0, 0, 0, time.UTC), Ticks: []TickSnap{{Ticker: "SBER", Action: "HOLD"}}})
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

func TestReplayReaderRejectsAmbiguousRecords(t *testing.T) {
	valid := validCycleLine(t)
	tests := map[string][]byte{
		"invalid JSON after valid prefix": append(append([]byte{}, valid...), []byte("{broken}\n")...),
		"duplicate timestamp":             append(append([]byte{}, valid...), valid...),
		"unterminated line":               valid[:len(valid)-1],
		"empty stream":                    nil,
		"duplicate JSON field":            []byte("{\"ts\":\"2026-10-01T11:00:00Z\",\"ts\":\"2026-10-01T12:00:00Z\"}\n"),
		"duplicate configuration key":     []byte("{\"ts\":\"2026-10-01T11:00:00Z\",\"cfgF\":{\"MaxShare\":0.1,\"MaxShare\":0.9}}\n"),
		"blank line":                      []byte("\n"),
		"unknown schema field":            []byte("{\"ts\":\"2026-10-01T11:00:00Z\",\"futureSchema\":true}\n"),
		"wrong day":                       bytes.ReplaceAll(valid, []byte("2026-10-01"), []byte("2026-10-02")),
		"missing time":                    []byte("{\"t\":[{\"tk\":\"SBER\"}]}\n"),
		"trailing JSON":                   append(append([]byte{}, valid[:len(valid)-1]...), []byte(" {}\n")...),
		"duplicate ticker":                []byte("{\"ts\":\"2026-10-01T11:00:00Z\",\"t\":[{\"tk\":\"SBER\"},{\"tk\":\"SBER\"}]}\n"),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := readCycleRecords(context.Background(), bytes.NewReader(data), "2026-10-01", 1<<20, 1<<16)
			if err == nil || got != nil {
				t.Fatalf("got records=%d err=%v", len(got), err)
			}
		})
	}
}

func TestReplayReaderBoundsAndCancellation(t *testing.T) {
	valid := validCycleLine(t)
	for _, limits := range [][2]int{{len(valid) - 1, 1024}, {1 << 20, 32}} {
		got, err := readCycleRecords(context.Background(), bytes.NewReader(valid), "2026-10-01", int64(limits[0]), limits[1])
		if err == nil || got != nil {
			t.Fatalf("bounds not enforced: %d %v", len(got), err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := readCycleRecords(ctx, bytes.NewReader(valid), "2026-10-01", 1<<20, 1024)
	if got != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestReplayReaderValidatesActualGzipSuffix(t *testing.T) {
	for _, corrupt := range []string{"crc", "truncate", "json"} {
		t.Run(corrupt, func(t *testing.T) {
			var data bytes.Buffer
			gz := gzip.NewWriter(&data)
			_, _ = gz.Write(validCycleLine(t))
			if corrupt == "json" {
				_, _ = gz.Write([]byte("bad JSON\n"))
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			b := data.Bytes()
			if corrupt == "crc" {
				b[len(b)-8] ^= 1
			}
			if corrupt == "truncate" {
				b = b[:len(b)-5]
			}
			root := t.TempDir()
			path := filepath.Join(root, "2026", "10", "2026-10-01.jsonl.gz")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, b, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadDay(root, "2026-10-01")
			if err == nil || got != nil {
				t.Fatalf("corrupt day returned %d records: %v", len(got), err)
			}
		})
	}
}

func TestReplayReaderAcceptsConcatenatedCompleteMembers(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		w := NewWriter(root)
		if err := w.Write(CycleSnap{Ts: base.Add(time.Duration(i) * time.Hour), Ticks: []TickSnap{{Ticker: "SBER"}}}); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadDay(root, "2026-10-01")
	if err != nil || len(got) != 2 {
		t.Fatalf("restart stream: %d %v", len(got), err)
	}
}

func TestReplayReaderRejectsInvalidDateBeforeOpening(t *testing.T) {
	for _, day := range []string{"2026-02-30", "2026-1-01", "../../private", "2026-10-01/../../x"} {
		if _, err := ReadDay(t.TempDir(), day); err == nil || !strings.Contains(err.Error(), "ГГГГ") {
			t.Fatalf("invalid date %q: %v", day, err)
		}
	}
}
