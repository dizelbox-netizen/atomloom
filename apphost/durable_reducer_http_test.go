package apphost

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type reducerHTTPTrackedBody struct {
	reader io.Reader
	reads  int
}

func (b *reducerHTTPTrackedBody) Read(p []byte) (int, error) {
	b.reads++
	return b.reader.Read(p)
}
func (*reducerHTTPTrackedBody) Close() error { return nil }

func TestDurableReducerHTTPStrictRequestGate(t *testing.T) {
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, false, al.Pure)
	store := &al.Memory{}
	r := reducerTestOpen(t, store, p, []byte(`{"count":0}`), 2)
	token := []byte(strings.Repeat("a", DurableReducerTokenBytes))
	const authority = "127.0.0.1:9876"
	for _, address := range []string{"127.0.0.1:0", "127.0.0.2:9876", "[::1]:9876", "localhost:9876", "0.0.0.0:9876"} {
		if h, e := NewDurableReducerHandler(r, address, token); h != nil || !al.Is(e, al.Denied) {
			t.Fatal("nonprofile address accepted")
		}
	}
	for _, bad := range [][]byte{nil, []byte("short"), []byte(strings.Repeat("A", 64)), []byte(strings.Repeat("g", 64))} {
		if h, e := NewDurableReducerHandler(r, authority, bad); h != nil || !al.Is(e, al.Invalid) {
			t.Fatal("malformed token accepted")
		}
	}
	handler, e := NewDurableReducerHandler(r, authority, token)
	if e != nil {
		t.Fatal(e)
	}
	bearer := "Bearer " + string(token)
	// The handler must retain the digest, not the caller's mutable byte slice.
	clear(token)
	body := []byte(`{"delta":2}`)
	type reply struct {
		code  int
		body  []byte
		reads int
		h     http.Header
	}
	send := func(id string, raw []byte, mutate func(*http.Request)) reply {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/apply", nil)
		request.Host = authority
		request.Header.Set("Authorization", bearer)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", id)
		tracked := &reducerHTTPTrackedBody{reader: bytes.NewReader(raw)}
		request.Body = tracked
		request.ContentLength = int64(len(raw))
		if mutate != nil {
			mutate(request)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request)
		if w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Credentials") != "" ||
			w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
			bytes.Contains(w.Body.Bytes(), []byte(strings.Repeat("a", 64))) {
			t.Fatal("unsafe response headers or bearer disclosure")
		}
		return reply{w.Code, bytes.Clone(w.Body.Bytes()), tracked.reads, w.Header()}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*http.Request)
		status int
	}{
		{"no-token", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"wrong-token", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 64)) }, 401},
		{"duplicate-token", func(r *http.Request) { r.Header.Add("Authorization", bearer) }, 401},
		{"comma-token", func(r *http.Request) { r.Header.Set("Authorization", bearer+", "+bearer) }, 401},
		{"wrong-host", func(r *http.Request) { r.Host = "localhost:9876" }, 403},
		{"same-origin-still-denied", func(r *http.Request) { r.Header.Set("Origin", "http://"+authority) }, 403},
		{"duplicate-origin", func(r *http.Request) {
			r.Header.Add("Origin", "http://"+authority)
			r.Header.Add("Origin", "https://example.invalid")
		}, 403},
		{"empty-origin", func(r *http.Request) { r.Header.Set("Origin", "") }, 403},
		{"cookie", func(r *http.Request) { r.Header.Set("Cookie", "x=y") }, 403},
		{"fetch-metadata", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-origin") }, 403},
		{"query", func(r *http.Request) { r.URL.RawQuery = "q=x" }, 404},
		{"empty-query", func(r *http.Request) { r.URL.ForceQuery = true }, 404},
		{"encoded-path", func(r *http.Request) { r.URL.RawPath = "/api/%61pply" }, 404},
		{"other-path", func(r *http.Request) { r.URL.Path = "/api/state" }, 404},
		{"absolute-request-target", func(r *http.Request) { r.URL.Scheme = "http"; r.URL.Host = authority }, 404},
		{"get", func(r *http.Request) { r.Method = http.MethodGet }, 405},
		{"preflight", func(r *http.Request) { r.Method = http.MethodOptions }, 405},
		{"no-id", func(r *http.Request) { r.Header.Del("Idempotency-Key") }, 400},
		{"duplicate-id", func(r *http.Request) { r.Header.Add("Idempotency-Key", "id") }, 400},
		{"bad-id", func(r *http.Request) { r.Header.Set("Idempotency-Key", "bad id") }, 400},
		{"no-content-type", func(r *http.Request) { r.Header.Del("Content-Type") }, 415},
		{"duplicate-content-type", func(r *http.Request) { r.Header.Add("Content-Type", "application/json") }, 415},
		{"non-json", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{"wrong-charset", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=latin1") }, 415},
		{"unknown-param", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; boundary=oops") }, 415},
		{"content-encoding", func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }, 415},
		{"trailer", func(r *http.Request) { r.Trailer = http.Header{"X-Late": nil} }, 415},
		{"declared-oversize", func(r *http.Request) { r.ContentLength = MaxDurableReducerRequestBytes + 1 }, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := send("id", body, tc.mutate)
			if got.code != tc.status || got.reads != 0 {
				t.Fatalf("status=%d body reads=%d, want %d zero reads", got.code, got.reads, tc.status)
			}
			if rev, raw := reducerSnapshot(t, store); rev != 0 || len(raw) != 0 || count.Load() != 0 {
				t.Fatal("refused HTTP request mutated Store or dispatched")
			}
		})
	}
	if got := send("id", bytes.Repeat([]byte{'x'}, MaxDurableReducerRequestBytes+1), func(r *http.Request) { r.ContentLength = -1 }); got.code != 413 || got.reads == 0 {
		t.Fatal("streamed oversized body was not bounded")
	}
	if got := send("id", []byte(`{"delta":1,"delta":2}`), nil); got.code != 400 || got.reads == 0 {
		t.Fatal("invalid JSON object did not reject")
	}
	if rev, raw := reducerSnapshot(t, store); rev != 0 || len(raw) != 0 || count.Load() != 0 {
		t.Fatal("invalid body mutated Store or dispatched")
	}
	want := reducerExpected(t, p, "id", body, 1, 2)
	got := send("id", body, func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=utf-8") })
	if got.code != 200 || !bytes.Equal(got.body, want) || count.Load() != 1 || got.h.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatal("wrong exact committed HTTP receipt", got.code, count.Load())
	}
	rev, before := reducerSnapshot(t, store)
	if replay := send("id", body, nil); replay.code != 200 || !bytes.Equal(replay.body, want) || count.Load() != 1 {
		t.Fatal("HTTP replay changed receipt or dispatched")
	}
	if conflict := send("id", []byte(`{ "delta":2}`), nil); conflict.code != 409 || count.Load() != 1 {
		t.Fatal("changed exact bytes did not conflict")
	}
	if now, after := reducerSnapshot(t, store); now != rev || !bytes.Equal(before, after) || rev != 1 {
		t.Fatal("HTTP replay or conflict changed committed Store")
	}
	// Unknown length uses the bounded stream reader, not only the declared
	// Content-Length check. Exactly the byte ceiling remains usable.
	exact := append(bytes.Clone(body), bytes.Repeat([]byte{' '}, MaxDurableReducerRequestBytes-len(body))...)
	accepted := send("ceiling", exact, func(r *http.Request) { r.ContentLength = -1; r.TransferEncoding = []string{"chunked"} })
	if accepted.code != 200 || !bytes.Equal(accepted.body, reducerExpected(t, p, "ceiling", exact, 2, 4)) || count.Load() != 2 {
		t.Fatal("valid request at exact streamed byte ceiling refused")
	}
}
