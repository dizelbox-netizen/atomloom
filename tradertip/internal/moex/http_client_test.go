package moex

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"tradertip/internal/datacenter"
)

func TestLatestMinuteCandleUsesBoardArchiveAndRejectsAmbiguousDates(t *testing.T) {
	for _, tc := range []struct {
		name, rows string
		invalid    bool
	}{
		{"minute", `["2026-10-15 23:49:00","2011-12-15 10:01:00",1]`, false},
		{"duplicate", `["2026-10-15 23:49:00","2011-12-15 10:01:00",1],["2026-11-27 20:00:00","2026-11-27 19:00:00",1]`, true},
		{"reversed", `["2026-10-15 23:49:00","2026-11-27 20:00:00",1]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"borders":{"columns":["end","begin","interval"],"data":[` + tc.rows +
				`,["2026-11-27 00:00:00","2007-06-29 00:00:00",24]]}}`
			client, err := NewUsingHTTPClient(&http.Client{Timeout: time.Second, Transport: referenceTransport(
				func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "iss.moex.com" ||
						r.URL.Path != "/iss/engines/stock/markets/shares/boards/TQBR/securities/PIKK/candleborders.json" {
						t.Fatalf("unexpected candle borders source: %s", r.URL)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				},
			)}, datacenter.RetryOpts{}, 0)
			if err != nil {
				t.Fatal(err)
			}
			last, err := client.LatestMinuteCandle(context.Background(), "PIKK")
			if tc.invalid {
				if err == nil || !last.IsZero() {
					t.Fatal("invalid minute evidence admitted", last)
				}
			} else if err != nil || last.Format(time.RFC3339) != "2026-10-15T23:49:00+03:00" {
				t.Fatal("latest minute differs from the archive", last, err)
			}
		})
	}
}

func TestUsingHTTPClientRequiresTimeoutAndPreservesClient(t *testing.T) {
	for _, client := range []*http.Client{nil, {}, {Timeout: -time.Second}} {
		if _, err := NewUsingHTTPClient(client, datacenter.RetryOpts{}, 4); err == nil {
			t.Fatal("unbounded client accepted")
		}
	}
	client := &http.Client{Timeout: time.Second}
	c, err := NewUsingHTTPClient(client, datacenter.RetryOpts{Attempts: 1}, 4)
	if err != nil || c.http != client || c.retry.Attempts != 1 || c.limiter == nil {
		t.Fatal("injected client/policy lost", err)
	}
}
