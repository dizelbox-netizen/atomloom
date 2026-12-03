package marketmeta

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestMetadataFetchUsesOnePublicBoundedRequestAndReceiptClock(t *testing.T) {
	calls, clockCalls := 0, 0
	doer := doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		endpoint, _ := ReferenceURL("A")
		if r.Method != "GET" || r.URL.String() != endpoint || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("non-public request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(referenceFixture)))}, nil
	})
	s, err := FetchCurrent(context.Background(), doer, "A", func() time.Time {
		clockCalls++
		return fixtureTime.Add(time.Duration(clockCalls) * time.Second)
	})
	if err != nil || calls != 1 || clockCalls != 2 || !s.Info().KnownAt.Equal(fixtureTime.Add(2*time.Second)) || s.Info().DeclaredPeriod {
		t.Fatal("capture boundary failed", s, err)
	}
}

func TestMetadataFetchRejectsErrorsBudgetsAndInvalidTickerWithoutRetry(t *testing.T) {
	for _, do := range []doerFunc{
		func(*http.Request) (*http.Response, error) { return nil, errors.New("unavailable") },
		func(*http.Request) (*http.Response, error) { return nil, nil },
		func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("failed"))}, nil
		},
		func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", MaxSourceBytes+1)))}, nil
		},
	} {
		calls := 0
		doer := doerFunc(func(r *http.Request) (*http.Response, error) { calls++; return do(r) })
		if _, err := FetchCurrent(context.Background(), doer, "A", func() time.Time { return fixtureTime }); err == nil || calls != 1 {
			t.Fatal("failed response retried or accepted")
		}
	}
	calls := 0
	doer := doerFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected") })
	if _, err := FetchCurrent(context.Background(), doer, "A/../B", nil); err == nil || calls != 0 {
		t.Fatal("invalid ticker reached network")
	}
}
