package moex

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func contractArchivePage(t *testing.T, name string) (map[string]any, [][]any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "mcc1", name))
	if err != nil {
		t.Fatal(err)
	}
	// Keep original number text while re-encoding a source page through the
	// synthetic HTTP transport. This test does not perform network acquisition.
	var page map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&page); err != nil {
		t.Fatal(err)
	}
	block := page["candles"].(map[string]any)
	columns := block["columns"].([]any)
	rows := block["data"].([]any)
	nativeRows := make([][]any, len(rows))
	for i, row := range rows {
		nativeRows[i] = row.([]any)
	}
	return map[string]any{"candles": map[string]any{"columns": columns, "data": nativeRows}}, nativeRows
}

func TestCandleContractArchivedValidControl(t *testing.T) {
	page, rows := contractArchivePage(t, "valid-2016.json")
	var expected []struct {
		PriceBits [4]uint64
		Volume    int
		BeginUnix int64
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "mcc1", "valid-control.json"))
	if err != nil || json.Unmarshal(raw, &expected) != nil {
		t.Fatal("independent Decimal/IEEE control unavailable", err)
	}
	c, _ := contractClient(t, func(offset int) (any, error) {
		if offset == 0 {
			return page, nil
		}
		return contractPage(contractColumns(), [][]any{}), nil
	})
	from := time.Date(2016, 11, 1, 0, 0, 0, 0, moscowLoc)
	got, err := c.Candles(context.Background(), "SBER", 1, from, from.AddDate(0, 0, 13))
	if err != nil || len(got) != len(rows) || len(got) != len(expected) {
		t.Fatal("archived valid page did not survive", len(got), err)
	}
	for i, candle := range got {
		bits := [4]uint64{math.Float64bits(candle.Open), math.Float64bits(candle.Close), math.Float64bits(candle.High), math.Float64bits(candle.Low)}
		if bits != expected[i].PriceBits || candle.Volume != expected[i].Volume || candle.Begin.Unix() != expected[i].BeginUnix {
			t.Fatal("archived values differ from independently calculated control", i)
		}
	}
}

func TestCandleContractArchivedRejectedPagesRemainRejected(t *testing.T) {
	for _, sample := range []struct{ name, ticker string }{{"rejected-sber-2017.json", "SBER"}, {"rejected-lkoh-2017.json", "LKOH"}} {
		t.Run(sample.name, func(t *testing.T) {
			page, _ := contractArchivePage(t, sample.name)
			c, _ := contractClient(t, func(offset int) (any, error) {
				if offset == 0 {
					return page, nil
				}
				return contractPage(contractColumns(), [][]any{}), nil
			})
			from := time.Date(2017, 11, 28, 0, 0, 0, 0, moscowLoc)
			got, err := c.Candles(context.Background(), sample.ticker, 1, from, from.AddDate(0, 0, 13))
			if err == nil || got != nil {
				t.Fatal("previously quarantined invalid OHLC accepted", len(got), err)
			}
		})
	}
}
