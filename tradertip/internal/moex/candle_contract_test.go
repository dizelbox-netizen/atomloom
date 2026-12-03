package moex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type candleContractTransport func(*http.Request) (*http.Response, error)

func (f candleContractTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func contractColumns() []string { return []string{"open", "close", "high", "low", "volume", "begin"} }
func contractRow(minute int) []any {
	return []any{100.25, 100.5, 101, 99, 17, time.Date(2020, 1, 9, 10, 0, 0, 0, moscowLoc).Add(time.Duration(minute) * time.Minute).Format("2006-01-02 15:04:05")}
}
func contractTimes() (time.Time, time.Time) {
	a := time.Date(2020, 1, 9, 0, 0, 0, 0, moscowLoc)
	return a, a.Add(23*time.Hour + 59*time.Minute)
}
func contractClient(t *testing.T, pages func(int) (any, error)) (*Client, *int) {
	t.Helper()
	requests := new(int)
	c := New(time.Second)
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		*requests++
		if *requests > 8 || r.URL.Host != "iss.moex.com" || r.Method != http.MethodGet {
			return nil, fmt.Errorf("unexpected or excessive synthetic candle request")
		}
		offset, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			return nil, err
		}
		value, err := pages(offset)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	})
	return c, requests
}
func contractPage(columns []string, rows [][]any) any {
	return map[string]any{"candles": map[string]any{"columns": columns, "data": rows}}
}

func TestCandleContractMalformedSourcesAreErrorsNotCandles(t *testing.T) {
	for _, scenario := range []string{"missing_ohlc", "short_row", "duplicate_columns", "invalid_ohlc", "nonfinite", "fractional_volume", "negative_volume", "null_volume", "time_type", "duplicate_time", "reversed_time", "null_rows"} {
		t.Run(scenario, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Errorf("malformed source panicked instead of returning error: %v", recovered)
				}
			}()
			columns, rows := contractColumns(), [][]any{contractRow(0)}
			switch scenario {
			case "missing_ohlc":
				columns, rows = []string{"close", "volume", "begin"}, [][]any{{100.5, 17, contractRow(0)[5]}}
			case "short_row":
				rows[0] = rows[0][:1]
			case "duplicate_columns":
				columns = append(columns, "open")
				rows[0] = append(rows[0], 100.25)
			case "invalid_ohlc":
				rows[0][2], rows[0][3] = 99, 101
			case "nonfinite":
				rows[0][0] = "NaN"
			case "fractional_volume":
				rows[0][4] = 1.5
			case "negative_volume":
				rows[0][4] = -1
			case "null_volume":
				rows[0][4] = nil
			case "time_type":
				rows[0][5] = 20200109
			case "duplicate_time":
				rows = append(rows, contractRow(0))
			case "reversed_time":
				rows = [][]any{contractRow(1), contractRow(0)}
			case "null_rows":
				rows = nil
			}
			c, _ := contractClient(t, func(offset int) (any, error) {
				if offset == 0 {
					return contractPage(columns, rows), nil
				}
				return contractPage(contractColumns(), [][]any{}), nil
			})
			from, through := contractTimes()
			got, err := c.Candles(context.Background(), "SBER", 1, from, through)
			if err == nil || got != nil {
				t.Fatalf("invalid source accepted as candle history: rows=%v err=%v", got, err)
			}
		})
	}
}

func TestCandleContractShortNonemptyPagesRequireTerminalAndActualOffsets(t *testing.T) {
	var offsets []int
	c, _ := contractClient(t, func(offset int) (any, error) {
		offsets = append(offsets, offset)
		switch offset {
		case 0:
			return contractPage(contractColumns(), [][]any{contractRow(0), contractRow(1)}), nil
		case 2:
			return contractPage(contractColumns(), [][]any{contractRow(2)}), nil
		case 3:
			return contractPage(contractColumns(), [][]any{}), nil
		default:
			return nil, fmt.Errorf("offset skipped observed rows: %d", offset)
		}
	})
	from, through := contractTimes()
	got, err := c.Candles(context.Background(), "SBER", 1, from, through)
	if err != nil || len(got) != 3 || fmt.Sprint(offsets) != "[0 2 3]" {
		t.Fatal("short page was mistaken for complete history", len(got), offsets, err)
	}
}

func TestCandleContractReindexesEveryPage(t *testing.T) {
	c, _ := contractClient(t, func(offset int) (any, error) {
		if offset == 0 {
			rows := make([][]any, 500)
			for i := range rows {
				rows[i] = contractRow(i)
			}
			return contractPage(contractColumns(), rows), nil
		}
		if offset == 500 {
			r := contractRow(500)
			return contractPage([]string{"begin", "volume", "low", "close", "open", "high"}, [][]any{{r[5], r[4], r[3], r[1], r[0], r[2]}}), nil
		}
		return contractPage(contractColumns(), [][]any{}), nil
	})
	from, through := contractTimes()
	got, err := c.Candles(context.Background(), "SBER", 1, from, through)
	if err != nil || len(got) != 501 || got[500].Open != 100.25 || got[500].Low != 99 || got[500].Volume != 17 {
		t.Fatal("later-page column order changed values or caused refusal", len(got), err)
	}
}

func TestCandleContractIntegerVolumeAboveFloatPrecision(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("64-bit volume boundary")
	}
	want := int64(9007199254740993)
	c, _ := contractClient(t, func(offset int) (any, error) {
		if offset != 0 {
			return contractPage(contractColumns(), [][]any{}), nil
		}
		row := contractRow(0)
		row[4] = want
		return contractPage(contractColumns(), [][]any{row}), nil
	})
	from, through := contractTimes()
	got, err := c.Candles(context.Background(), "SBER", 1, from, through)
	if err != nil || len(got) != 1 || int64(got[0].Volume) != want {
		t.Fatal("source integer volume lost precision", got, err)
	}
}

func TestCandleContractRejectsInvalidRequestsBeforeHTTP(t *testing.T) {
	for _, scenario := range []string{"ticker", "zero_interval", "negative_interval", "large_interval", "zero_time", "reversed_period", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			c, calls := contractClient(t, func(int) (any, error) {
				return contractPage(contractColumns(), [][]any{}), nil
			})
			from, through := contractTimes()
			ticker, interval := "SBER", 1
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch scenario {
			case "ticker":
				ticker = "SBER/../other"
			case "zero_interval":
				interval = 0
			case "negative_interval":
				interval = -1
			case "large_interval":
				interval = 1441
			case "zero_time":
				from = time.Time{}
			case "reversed_period":
				from, through = through, from
			case "canceled":
				cancel()
			}
			if rows, err := c.Candles(ctx, ticker, interval, from, through); err == nil || rows != nil || *calls != 0 {
				t.Fatal("invalid request performed HTTP or invented data", *calls, err)
			}
		})
	}
}

func TestCandleContractRejectsRepeatedFullPageWithoutLoop(t *testing.T) {
	rows := make([][]any, 500)
	for i := range rows {
		rows[i] = contractRow(i)
	}
	c, calls := contractClient(t, func(int) (any, error) {
		return contractPage(contractColumns(), rows), nil
	})
	from, through := contractTimes()
	if got, err := c.Candles(context.Background(), "SBER", 1, from, through); err == nil || got != nil || *calls != 2 {
		t.Fatal("server ignoring offset caused repeated ingestion or unbounded pagination", *calls, err)
	}
}

func TestCandleContractBoundsJSONAndRetainsIntegralDecimalVolume(t *testing.T) {
	for _, scenario := range []string{"duplicate_key", "trailing_json", "oversized_page", "huge_exponent", "integral_decimal"} {
		t.Run(scenario, func(t *testing.T) {
			row := contractRow(0)
			if scenario == "huge_exponent" {
				row[4] = "0e-1000000000"
			}
			if scenario == "integral_decimal" {
				row[4] = json.Number("1.7e1")
			}
			raw, err := json.Marshal(contractPage(contractColumns(), [][]any{row}))
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "duplicate_key":
				raw = []byte("{" + string(raw[1:len(raw)-1]) + "," + string(raw[1:len(raw)-1]) + "}")
			case "trailing_json":
				raw = append(raw, []byte(" {}")...)
			case "oversized_page":
				raw = append(raw, []byte(strings.Repeat(" ", 4<<20))...)
			}
			c := New(time.Second)
			c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
				body := string(raw)
				if r.URL.Query().Get("start") != "0" {
					empty, _ := json.Marshal(contractPage(contractColumns(), [][]any{}))
					body = string(empty)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})
			from, through := contractTimes()
			got, err := c.Candles(context.Background(), "SBER", 1, from, through)
			if scenario == "integral_decimal" {
				if err != nil || len(got) != 1 || got[0].Volume != 17 {
					t.Fatal("exact integral decimal/scientific volume refused or rounded", got, err)
				}
			} else if err == nil || got != nil {
				t.Fatal("invalid or oversized source document accepted", scenario, err)
			}
		})
	}
}
