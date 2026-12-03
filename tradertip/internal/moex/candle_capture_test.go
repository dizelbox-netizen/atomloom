package moex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/datacenter"
)

func captureFixture(t *testing.T, count, size int) (*Client, CandleCaptureRequest, CandleLimits, *[]int) {
	t.Helper()
	from, through := contractTimes()
	request := CandleCaptureRequest{Binding: captureHash([]byte("synthetic research plan")), Ticker: "SBER", Interval: 1, From: from, Through: through}
	c := New(time.Second)
	trace := &[]int{}
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "iss.moex.com" || r.Method != http.MethodGet || len(*trace) > 80 {
			return nil, fmt.Errorf("unexpected synthetic capture request")
		}
		offset, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			return nil, err
		}
		*trace = append(*trace, offset)
		var rows = [][]any{}
		for i := offset; i < count && i < offset+size; i++ {
			rows = append(rows, contractRow(i))
		}
		raw, _ := json.Marshal(contractPage(contractColumns(), rows))
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	})
	return c, request, CandleLimits{MaxRows: 1000, MaxBytes: 1 << 20, MaxRequests: 100}, trace
}

func TestCandleCaptureExactLegacyValuesAndTerminalReplay(t *testing.T) {
	for _, interval := range []int{1, 5, 10, 1440} {
		t.Run(strconv.Itoa(interval), func(t *testing.T) {
			c, request, limits, trace := captureFixture(t, 7, 3)
			request.Interval = interval
			root := t.TempDir()
			out, err := c.CaptureCandles(context.Background(), root, request, limits)
			if err != nil || !out.Complete || out.Rows != 7 || out.NextOffset != 7 || !reflect.DeepEqual(*trace, []int{0, 3, 6, 7}) {
				t.Fatal(out, *trace, err)
			}
			got, version, err := LoadCapturedCandles(context.Background(), root, request, limits)
			if err != nil || version.SnapshotID != out.SnapshotID {
				t.Fatal(version, err)
			}
			legacy, err := c.Candles(context.Background(), request.Ticker, interval, request.From, request.Through)
			if err != nil || !reflect.DeepEqual(got, legacy) {
				t.Fatal("exact legacy series/aggregation differs", got, legacy, err)
			}
			before := len(*trace)
			if again, err := c.CaptureCandles(context.Background(), root, request, limits); err != nil || again != out || len(*trace) != before {
				t.Fatal("completed archive redownloaded", again, err)
			}
		})
	}
}

func TestCandleCaptureBudgetsRetainPrefixAndAllowContinuation(t *testing.T) {
	for _, kind := range []string{"rows", "requests", "bytes"} {
		t.Run(kind, func(t *testing.T) {
			c, request, limits, trace := captureFixture(t, 7, 2)
			if kind == "rows" {
				limits.MaxRows = 4
			}
			if kind == "requests" {
				limits.MaxRequests = 2
			}
			if kind == "bytes" {
				raw, _ := json.Marshal(contractPage(contractColumns(), [][]any{contractRow(0), contractRow(1)}))
				limits.MaxBytes = int64(len(raw)) * 2
			}
			root := t.TempDir()
			first, err := c.CaptureCandles(context.Background(), root, request, limits)
			if !errors.Is(err, ErrCandleBudget) || first.Complete || first.Rows != 4 || len(*trace) > 3 {
				t.Fatal("unbounded source or wrong prefix", first, *trace, err)
			}
			if partial, _, err := LoadCapturedCandles(context.Background(), root, request, limits); err == nil || partial != nil {
				t.Fatal("partial input admitted")
			}
			limits = CandleLimits{MaxRows: 1000, MaxBytes: 1 << 20, MaxRequests: 100}
			*trace = nil
			second, err := c.CaptureCandles(context.Background(), root, request, limits)
			if err != nil || !second.Complete || second.Rows != 7 || len(*trace) == 0 || (*trace)[0] != 3 {
				t.Fatal("prefix lost on resume", second, *trace, err)
			}
			got, _, err := LoadCapturedCandles(context.Background(), root, request, limits)
			if err != nil || len(got) != 7 {
				t.Fatal(got, err)
			}
		})
	}
}

func TestCandleCaptureChangedSourceRequestAndDiskRefuse(t *testing.T) {
	for _, fault := range []string{"request", "boundary", "prefix", "head", "missing_head", "symlink"} {
		t.Run(fault, func(t *testing.T) {
			c, request, limits, trace := captureFixture(t, 7, 2)
			root := t.TempDir()
			partial := limits
			partial.MaxRows = 4
			if _, err := c.CaptureCandles(context.Background(), root, request, partial); !errors.Is(err, ErrCandleBudget) {
				t.Fatal(err)
			}
			switch fault {
			case "request":
				request.Interval = 5
			case "boundary":
				prior := c.http.Transport
				c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Query().Get("start") == "3" {
						raw, _ := json.Marshal(contractPage(contractColumns(), [][]any{contractRow(2)}))
						return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}, nil
					}
					return prior.RoundTrip(r)
				})
			case "prefix":
				if err := os.WriteFile(capturePagePath(root, 1), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "head":
				if err := os.WriteFile(filepath.Join(root, "head.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing_head":
				if err := os.Remove(filepath.Join(root, "head.json")); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Rename(capturePagePath(root, 2), filepath.Join(root, "retained-page.json")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, "retained-page.json"), capturePagePath(root, 2)); err != nil {
					t.Fatal(err)
				}
			}
			_, err := c.CaptureCandles(context.Background(), root, request, limits)
			if err == nil {
				_, _, err = LoadCapturedCandles(context.Background(), root, request, limits)
			}
			if err == nil {
				t.Fatal("changed source/capture silently admitted", fault, *trace)
			}
		})
	}
}

func TestCandleCaptureUnacknowledgedPageRecoversWithoutDuplicate(t *testing.T) {
	c, request, limits, trace := captureFixture(t, 7, 3)
	root := t.TempDir()
	if out, err := c.CaptureCandles(context.Background(), root, request, limits); err != nil || !out.Complete {
		t.Fatal(out, err)
	}
	// Retain all immutable page files, restore the last nonterminal head: the
	// terminal page was durable but its head acknowledgement was interrupted.
	raw, err := os.ReadFile(capturePagePath(root, 4))
	if err != nil {
		t.Fatal(err)
	}
	entry, rows, err := captureDecodePage(raw, request, mustCaptureID(t, request))
	if err != nil || len(rows) != 0 {
		t.Fatal(err)
	}
	state := captureState{request, captureHead{Schema: "moex-candle-capture-v1", Request: entry.Request, Last: entry.Previous, Pages: 3, Rows: 7}}
	head, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(root, "head.json"), head, 0600); err != nil {
		t.Fatal(err)
	}
	*trace = nil
	out, err := c.CaptureCandles(context.Background(), root, request, limits)
	if err != nil || !out.Complete || !reflect.DeepEqual(*trace, []int{6}) {
		t.Fatal("orphan terminal was fetched/ignored", out, *trace, err)
	}
	if got, _, err := LoadCapturedCandles(context.Background(), root, request, limits); err != nil || len(got) != 7 {
		t.Fatal(got, err)
	}
}

func mustCaptureID(t *testing.T, request CandleCaptureRequest) string {
	t.Helper()
	id, err := captureRequestID(request)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCandleLimitsPublicAPICancelAndRetryByteBoundary(t *testing.T) {
	for _, kind := range []string{"rows", "bytes", "requests", "canceled", "invalid"} {
		t.Run(kind, func(t *testing.T) {
			c, request, limits, trace := captureFixture(t, 7, 2)
			switch kind {
			case "rows":
				limits.MaxRows = 3
			case "bytes":
				limits.MaxBytes = 10
			case "requests":
				limits.MaxRequests = 1
			case "invalid":
				limits.MaxRows = -1
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if kind == "canceled" {
				cancel()
			}
			ctx, err := WithCandleLimits(ctx, limits)
			if kind == "invalid" || kind == "canceled" {
				if err == nil || len(*trace) != 0 {
					t.Fatal(err, *trace)
				}
				return
			}
			c.retry = datacenter.RetryOpts{Attempts: 4, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}
			got, err := c.Candles(ctx, request.Ticker, 1, request.From, request.Through)
			if !errors.Is(err, ErrCandleBudget) || got != nil {
				t.Fatal(got, err)
			}
			if kind == "bytes" && len(*trace) != 1 {
				t.Fatal("budget refusal retried HTTP", *trace)
			}
		})
	}
}

func TestCandleCaptureCrashHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_MCA1_CHILD_ROOT")
	if root == "" {
		t.Skip("subprocess helper")
	}
	c, request, limits, _ := captureFixture(t, 7, 2)
	prior := c.http.Transport
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("start") == "2" {
			os.Exit(73)
		}
		return prior.RoundTrip(r)
	})
	_, _ = c.CaptureCandles(context.Background(), root, request, limits)
	t.Fatal("child death point missed")
}

func TestCandleCaptureActualProcessDeathReleasesLockAndResumes(t *testing.T) {
	root := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestCandleCaptureCrashHelper$")
	child.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_MCA1_CHILD_ROOT=" + root}
	raw, err := child.CombinedOutput()
	var failure *exec.ExitError
	if !errors.As(err, &failure) || failure.ExitCode() != 73 {
		t.Fatal("child did not reach durable-prefix death", string(raw), err)
	}
	c, request, limits, trace := captureFixture(t, 7, 2)
	out, err := c.CaptureCandles(context.Background(), root, request, limits)
	if err != nil || !out.Complete || len(*trace) == 0 || (*trace)[0] != 1 {
		t.Fatal("process death lost prefix/lock", out, *trace, err)
	}
}

func TestCandleCaptureWriterLockAndLargeReplayRefusal(t *testing.T) {
	c, request, limits, trace := captureFixture(t, 7, 2)
	root := t.TempDir()
	release, err := captureLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CaptureCandles(context.Background(), root, request, limits); err == nil || len(*trace) != 0 {
		release()
		t.Fatal("concurrent acquisition allowed", err)
	}
	release()
	if _, err := c.CaptureCandles(context.Background(), root, request, limits); err != nil {
		t.Fatal(err)
	}
	limits.MaxRows = 3
	if rows, out, err := LoadCapturedCandles(context.Background(), root, request, limits); !errors.Is(err, ErrCandleBudget) || rows != nil || !out.Complete {
		t.Fatal("complete large source truncated as successful load", out, rows, err)
	}
}

func TestCandleCaptureLargeSourceCompletesWithUnchangedSmallAllowance(t *testing.T) {
	c, request, limits, _ := captureFixture(t, 13, 2)
	root := t.TempDir()
	limits.MaxRows = 4
	var capture CandleCapture
	for calls := 0; calls < 10; calls++ {
		var err error
		capture, err = c.CaptureCandles(context.Background(), root, request, limits)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrCandleBudget) {
			t.Fatal(err)
		}
	}
	if !capture.Complete || capture.Rows != 13 {
		t.Fatal("finite acquisition did not progress under unchanged budget", capture)
	}
	var cursor CandleReplayCursor
	var got []Candle
	for calls := 0; calls < 10; calls++ {
		var err error
		cursor, err = VisitCapturedCandles(context.Background(), root, request, limits, cursor, func(page int, rows []Candle) error { got = append(got, rows...); return nil })
		if err == nil {
			break
		}
		if !errors.Is(err, ErrCandleBudget) {
			t.Fatal(err)
		}
	}
	if !cursor.Complete || len(got) != 13 || cursor.Rows != 13 {
		t.Fatal("bounded page replay lost history", cursor, len(got))
	}
	for i, row := range got {
		if row.Begin != time.Date(2020, 1, 9, 10, i, 0, 0, moscowLoc) || row.Volume != 17 || row.Open != 100.25 {
			t.Fatal("duplicate/changed replay row", i, row)
		}
	}
	bad := cursor
	bad.Rows--
	if _, err := VisitCapturedCandles(context.Background(), root, request, limits, bad, func(int, []Candle) error { t.Fatal("changed cursor reached consumer"); return nil }); err == nil {
		t.Fatal("changed cursor admitted")
	}
}

func TestCandleCaptureReplayConsumerFailureDoesNotAdvanceCursor(t *testing.T) {
	c, request, limits, _ := captureFixture(t, 7, 2)
	root := t.TempDir()
	if _, err := c.CaptureCandles(context.Background(), root, request, limits); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("synthetic consumer not durable")
	cursor, err := VisitCapturedCandles(context.Background(), root, request, limits, CandleReplayCursor{}, func(int, []Candle) error { return refused })
	if !errors.Is(err, refused) || cursor.NextPage != 1 || cursor.Rows != 0 || cursor.Complete {
		t.Fatal("unacknowledged consumer advanced", cursor, err)
	}
	var got []Candle
	cursor, err = VisitCapturedCandles(context.Background(), root, request, limits, cursor, func(_ int, rows []Candle) error { got = append(got, rows...); return nil })
	if err != nil || !cursor.Complete || len(got) != 7 {
		t.Fatal(cursor, len(got), err)
	}
}

func TestCandleCaptureActualLocalHTTPTruncationRetryAndExactReceipt(t *testing.T) {
	c, request, limits, _ := captureFixture(t, 5, 2)
	var mu sync.Mutex
	var wire []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			http.Error(w, "bad synthetic offset", 400)
			return
		}
		mu.Lock()
		wire = append(wire, offset)
		first := len(wire) == 1
		mu.Unlock()
		if first {
			w.Header().Set("Content-Length", "1000")
			_, _ = io.WriteString(w, "{\"candles\":")
			return
		}
		rows := [][]any{}
		for i := offset; i < 5 && i < offset+2; i++ {
			rows = append(rows, contractRow(i))
		}
		raw, _ := json.Marshal(contractPage(contractColumns(), rows))
		_, _ = w.Write(append(raw, '\n'))
	}))
	defer server.Close()
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "iss.moex.com" {
			return nil, fmt.Errorf("unexpected non-synthetic host")
		}
		local := r.Clone(r.Context())
		address := *r.URL
		local.URL = &address
		local.URL.Scheme = "http"
		local.URL.Host = strings.TrimPrefix(server.URL, "http://")
		return transport.RoundTrip(local)
	})
	c.retry = datacenter.RetryOpts{Attempts: 3, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}
	root := t.TempDir()
	out, err := c.CaptureCandles(context.Background(), root, request, limits)
	mu.Lock()
	trace := append([]int(nil), wire...)
	mu.Unlock()
	if err != nil || !out.Complete || out.Rows != 5 || !reflect.DeepEqual(trace, []int{0, 0, 2, 4, 5}) {
		t.Fatal(out, trace, err)
	}
	raw, err := os.ReadFile(capturePagePath(root, 1))
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := captureDecodePage(raw, request, mustCaptureID(t, request))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(contractPage(contractColumns(), [][]any{contractRow(0), contractRow(1)}))
	if string(entry.Response) != string(append(want, '\n')) {
		t.Fatal("exact received HTTP body was re-encoded or partial attempt became a page")
	}
	if rows, _, err := LoadCapturedCandles(context.Background(), root, request, limits); err != nil || len(rows) != 5 {
		t.Fatal(rows, err)
	}
}
