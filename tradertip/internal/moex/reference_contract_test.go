package moex

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

type referenceTransport func(*http.Request) (*http.Response, error)

func (f referenceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func referenceClient(t *testing.T, raw string) (*Client, *int) {
	t.Helper()
	calls := new(int)
	c := New(time.Second)
	c.http.Transport = referenceTransport(func(r *http.Request) (*http.Response, error) {
		*calls++
		if *calls != 1 || r.URL.Host != "iss.moex.com" || r.Method != http.MethodGet {
			t.Fatal("unexpected synthetic reference request", r.URL, *calls)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(raw)), Request: r}, nil
	})
	return c, calls
}

func referenceBlock(columns []string, rows [][]any) map[string]any {
	return map[string]any{"columns": columns, "data": rows}
}

func referenceJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestReferenceQuoteContract(t *testing.T) {
	for _, scenario := range []string{"canonical", "reordered", "wrong_ticker", "zero", "negative", "nonfinite", "duplicate_columns", "trailing_document", "unsafe_request", "over_bound"} {
		t.Run(scenario, func(t *testing.T) {
			columns := []string{"SECID", "LAST"}
			rows := [][]any{{"SBER", 100.25}}
			ticker := "SBER"
			switch scenario {
			case "reordered":
				columns, rows = []string{"LAST", "SECID"}, [][]any{{100.25, "SBER"}}
			case "wrong_ticker":
				rows[0][0] = "GAZP"
			case "zero":
				rows[0][1] = 0
			case "negative":
				rows[0][1] = -1
			case "nonfinite":
				rows[0][1] = "NaN"
			case "duplicate_columns":
				columns, rows = []string{"SECID", "LAST", "LAST"}, [][]any{{"SBER", 100.25, 200}}
			case "unsafe_request":
				ticker = "../GAZP"
			}
			raw := referenceJSON(t, map[string]any{
				"marketdata": referenceBlock(columns, rows),
				"securities": referenceBlock([]string{"SHORTNAME", "SECID"}, [][]any{{"Сбербанк", "SBER"}}),
			})
			if scenario == "canonical" {
				raw = referenceJSON(t, map[string]any{
					"marketdata": referenceBlock(columns, rows),
					"securities": referenceBlock([]string{"SECID", "SHORTNAME"}, [][]any{{"SBER", "Сбербанк"}}),
				})
			}
			if scenario == "trailing_document" {
				raw += " {}"
			}
			if scenario == "over_bound" {
				raw += strings.Repeat(" ", 4<<20)
			}
			client, calls := referenceClient(t, raw)
			price, name, err := client.LastPrice(context.Background(), ticker)
			if scenario == "canonical" || scenario == "reordered" {
				if err != nil || price != 100.25 || name != "Сбербанк" {
					t.Fatal("valid named quote changed", price, name, err)
				}
			} else if err == nil || price != 0 || name != "" {
				t.Fatal("invalid quote was admitted", price, name, err)
			}
			if scenario == "unsafe_request" && *calls != 0 {
				t.Fatal("unsafe ticker reached transport")
			}
		})
	}
}

func TestReferenceLotsContract(t *testing.T) {
	for _, scenario := range []string{"canonical", "fractional", "short_row", "null_rows", "duplicate_ticker", "duplicate_columns"} {
		t.Run(scenario, func(t *testing.T) {
			columns, rows := []string{"SECID", "LOTSIZE"}, [][]any{{"SBER", 10}, {"GAZP", "10"}}
			switch scenario {
			case "fractional":
				rows[0][1] = 10.5
			case "short_row":
				rows[0] = rows[0][:1]
			case "null_rows":
				rows = nil
			case "duplicate_ticker":
				rows = append(rows, []any{"SBER", 100})
			case "duplicate_columns":
				columns, rows = []string{"SECID", "LOTSIZE", "LOTSIZE"}, [][]any{{"SBER", 10, 100}}
			}
			client, _ := referenceClient(t, referenceJSON(t, map[string]any{"securities": referenceBlock(columns, rows)}))
			lots, err := client.LotSizes(context.Background())
			if scenario == "canonical" {
				if err != nil || len(lots) != 2 || lots["SBER"] != 10 || lots["GAZP"] != 10 {
					t.Fatal("valid lot references changed", lots, err)
				}
			} else if err == nil || lots != nil {
				t.Fatal("invalid lot source was admitted as a partial/complete map", lots, err)
			}
		})
	}
}

func TestReferenceSharesContract(t *testing.T) {
	for _, scenario := range []string{"canonical", "missing_classification", "numeric_nonstock", "invalid_turnover", "duplicate_ticker"} {
		t.Run(scenario, func(t *testing.T) {
			columns := []string{"SECID", "SECNAME", "SECTYPE"}
			rows := [][]any{{"SBER", "Сбербанк", "1"}, {"SBERP", "Сбербанк ап", "2"}, {"FUND", "Фонд", "4"}}
			marketRows := [][]any{{"SBER", 2000}, {"SBERP", nil}, {"FUND", 9000}}
			switch scenario {
			case "missing_classification":
				columns, rows = []string{"SECID", "SECNAME"}, [][]any{{"UNKNOWN", "Unknown"}}
			case "numeric_nonstock":
				rows[2][2] = 4
			case "invalid_turnover":
				marketRows[0][1] = "NaN"
			case "duplicate_ticker":
				rows = append(rows, rows[0])
			}
			client, _ := referenceClient(t, referenceJSON(t, map[string]any{
				"securities": referenceBlock(columns, rows),
				"marketdata": referenceBlock([]string{"SECID", "VALTODAY"}, marketRows),
			}))
			securities, err := client.Shares(context.Background())
			if scenario == "canonical" || scenario == "numeric_nonstock" {
				if err != nil || len(securities) != 2 || securities[0].Ticker != "SBER" || securities[1].Ticker != "SBERP" || securities[0].Turnover != 2000 || securities[1].Turnover != 0 {
					t.Fatal("stock classification or optional turnover changed", securities, err)
				}
			} else if err == nil || securities != nil {
				t.Fatal("unknown instrument/malformed universe was admitted", securities, err)
			}
		})
	}
}

func TestReferenceNumericContract(t *testing.T) {
	t.Run("fractional_integer", func(t *testing.T) {
		if _, err := toInt(1.5); err == nil {
			t.Fatal("fraction was silently truncated")
		}
	})
	t.Run("missing_integer", func(t *testing.T) {
		if _, err := toInt(nil); err == nil {
			t.Fatal("missing integer was fabricated as zero")
		}
	})
	t.Run("nonfinite_float", func(t *testing.T) {
		if _, err := toFloat(math.Inf(1)); err == nil {
			t.Fatal("nonfinite float accepted")
		}
	})
}
