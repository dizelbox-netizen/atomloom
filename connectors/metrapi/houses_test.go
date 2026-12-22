package metrapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func jsonPage(body string, status int) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

func TestFetchHousesPreservesFiltersAcrossCursorPages(t *testing.T) {
	poly := []Point{{58_704_000, 49_425_000}, {58_704_000, 49_600_000}, {58_754_000, 49_600_000}, {58_754_000, 49_420_000}}
	const item = `{"source":"cian","source_id":"42","deal_type":"sale","realty_type":"house","lat":58.72,"lon":49.51,"price":4200000,"photos":["https://example.test/image"],"group_id":"group-A"}`
	calls, waits := 0, 0
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		q := req.URL.Query()
		if req.Method != "GET" || req.URL.Host != apiHost || req.URL.Scheme != "https" || req.URL.Path != "/v1/items" ||
			req.Header.Get("X-Api-Key") != "metrapi_fixture123" || strings.Contains(req.URL.String(), "fixture123") ||
			q.Get("region") != "Кировская область" || q.Get("realty_type") != "house" || q.Get("deal_type") != "sale" ||
			!strings.HasPrefix(q.Get("poly"), "58.704000,49.425000;") || strings.Contains(q.Get("fields"), "phone") ||
			strings.Contains(q.Get("fields"), "seller") {
			t.Fatal(req.URL, req.Method)
		}
		if calls == 1 && q.Get("cursor") == "" {
			return jsonPage(`{"items":[],"next_cursor":"opaque+cursor"}`, 200), nil
		}
		if calls == 2 && waits == 1 && q.Get("cursor") == "opaque+cursor" {
			return jsonPage(`{"items":[`+item+`],"next_cursor":null}`, 200), nil
		}
		t.Fatalf("unexpected page %d", calls)
		return nil, nil
	})}
	rows, err := fetch(context.Background(), "metrapi_fixture123", poly, client, func(context.Context) error { waits++; return nil })
	if err != nil || len(rows) != 1 || rows[0].Source != "cian" || rows[0].Price.String() != "4200000" || calls != 2 {
		t.Fatal(rows, err, calls)
	}
}

func TestFetchHousesNeverReturnsPartialResults(t *testing.T) {
	poly := []Point{{58_704_000, 49_425_000}, {58_704_000, 49_600_000}, {58_754_000, 49_600_000}}
	for _, item := range []struct {
		status int
		body   string
		code   al.Code
	}{{429, `{}`, al.Temporary}, {200, `{"items":[],"next_cursor":"same"}`, al.Conflict}, {200, `{"items":[]}`, al.Invalid}} {
		calls := 0
		client := &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return jsonPage(`{"items":[{"source":"cian","source_id":"1","deal_type":"sale","realty_type":"house","lat":58.72,"lon":49.51}],"next_cursor":"same"}`, 200), nil
			}
			return jsonPage(item.body, item.status), nil
		})}
		out, err := fetch(context.Background(), "metrapi_fixture123", poly, client, func(context.Context) error { return nil })
		if out != nil || !al.Is(err, item.code) || calls != 2 {
			t.Fatal(out, err, calls)
		}
	}
}
