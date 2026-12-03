package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func syntheticPage(start, count int) []byte {
	rows := make([][]any, 0)
	for i := start; i < count && i < start+2; i++ {
		rows = append(rows, []any{100, 101, 102, 99, 100, fmt.Sprintf("2024-01-10 10:%02d:00", i)})
	}
	raw, _ := json.Marshal(map[string]any{"candles": map[string]any{"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows}})
	return raw
}

func syntheticResponse(raw []byte) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), ContentLength: int64(len(raw))}
}

func fixture(t *testing.T, count int) ([]string, dependencies, *[]int) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "capture")
	args := []string{"--ticker", "SBER", "--from", "2024-01-10T00:00:00+03:00", "--as-of", "2024-01-10T23:59:59+03:00", "--interval", "1", "--directory", root, "--request-budget", "8", "--rps", "1000000"}
	trace := &[]int{}
	deps := dependencies{Now: func() time.Time { return time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC) }, Binary: func() (string, error) { return hash([]byte("synthetic executable")), nil }}
	deps.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "iss.moex.com" || !strings.HasSuffix(r.URL.Path, "/SBER/candles.json") {
			return nil, fmt.Errorf("unexpected synthetic request")
		}
		start, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			return nil, err
		}
		*trace = append(*trace, start)
		return syntheticResponse(syntheticPage(start, count)), nil
	})
	return args, deps, trace
}

func flagValue(args []string, name string) string {
	for i := range args {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
func replaceFlag(args []string, name, value string) []string {
	copy := append([]string(nil), args...)
	for i := range copy {
		if copy[i] == name {
			copy[i+1] = value
			return copy
		}
	}
	return append(copy, name, value)
}
func invoke(t *testing.T, args []string, deps dependencies) (captureReport, error) {
	t.Helper()
	var out, errs bytes.Buffer
	err := run(context.Background(), args, &out, &errs, deps)
	var report captureReport
	if out.Len() > 0 && json.Unmarshal(out.Bytes(), &report) != nil {
		t.Fatalf("invalid report: %s", out.Bytes())
	}
	return report, err
}
func readJSON(t *testing.T, path string, target any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, target) != nil {
		t.Fatalf("reading synthetic fixture %s: %v", path, err)
	}
}
func rewriteJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := encode(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureTinySourceAndNoNetworkResume(t *testing.T) {
	args, deps, trace := fixture(t, 4)
	got, err := invoke(t, args, deps)
	if err != nil || !got.StorageVerified || !got.CaptureComplete || got.Capture.Rows != 4 || got.InvocationWireAttempts != 3 || !reflect.DeepEqual(*trace, []int{0, 2, 4}) {
		t.Fatal(got, *trace, err)
	}
	if got.LiveApproved || got.TradingAuthorized || got.ModelTrained || got.PITValidated || got.MarketCoverageValidated {
		t.Fatal("storage success granted unrelated authority")
	}
	before := len(*trace)
	again, err := invoke(t, append(args, "--resume"), deps)
	if err != nil || !again.StorageVerified || again.Capture.SnapshotID != got.Capture.SnapshotID || len(*trace) != before || again.InvocationWireAttempts != 0 {
		t.Fatal(again, err)
	}
	root := flagValue(args, "--directory")
	var response wireResponse
	readJSON(t, filepath.Join(root, "wire", "000000000001.response.json"), &response)
	if !bytes.Equal(response.Body, syntheticPage(0, 4)) || response.BodySHA256 != hash(response.Body) {
		t.Fatal("exact observed bytes lost")
	}
}

func TestCaptureCorruptEarlierPageOnCompletedResume(t *testing.T) {
	args, deps, trace := fixture(t, 4)
	if _, err := invoke(t, args, deps); err != nil {
		t.Fatal(err)
	}
	before := len(*trace)
	path := filepath.Join(flagValue(args, "--directory"), "data", "pages", "000000000001.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := invoke(t, append(args, "--resume"), deps)
	if err == nil || got.StorageVerified || len(*trace) != before {
		t.Fatal("earlier corrupted page admitted or redownloaded", got, err)
	}
}

func TestCapturePlanRequestCannotDrift(t *testing.T) {
	args, deps, _ := fixture(t, 2)
	if _, err := invoke(t, args, deps); err != nil {
		t.Fatal(err)
	}
	root := flagValue(args, "--directory")
	var plan capturePlan
	readJSON(t, filepath.Join(root, "plan.json"), &plan)
	plan.Request.Ticker = "GAZP"
	rewriteJSON(t, filepath.Join(root, "plan.json"), plan)
	if _, err := openPlan(root, plan.Core, true, deps.Now()); err == nil {
		t.Fatal("changed derived source request accepted")
	}
}

func simpleWire(t *testing.T, base http.RoundTripper, maximum int) (*wireTransport, *http.Request, string) {
	t.Helper()
	root := t.TempDir()
	w, err := openWire(root, hash([]byte("plan")), maximum, 1<<20, base, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequest("GET", "https://iss.moex.com/iss/test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return w, r, root
}

func TestCaptureWireJournalAmbiguityRejected(t *testing.T) {
	for _, fault := range []string{"orphan", "missing_start", "renamed_start", "mutated_response", "nonregular"} {
		t.Run(fault, func(t *testing.T) {
			base := fakeTransport(func(*http.Request) (*http.Response, error) { return syntheticResponse([]byte("{}")), nil })
			w, r, root := simpleWire(t, base, 4)
			if _, err := w.RoundTrip(r); err != nil {
				t.Fatal(err)
			}
			first := filepath.Join(root, "wire", "000000000001.start.json")
			response := filepath.Join(root, "wire", "000000000001.response.json")
			switch fault {
			case "orphan":
				raw, err := os.ReadFile(response)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "wire", "000000000099.response.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "missing_start":
				if err := os.Remove(first); err != nil {
					t.Fatal(err)
				}
			case "renamed_start":
				if err := os.Rename(first, filepath.Join(root, "wire", "000000000002.start.json")); err != nil {
					t.Fatal(err)
				}
			case "mutated_response":
				if err := os.WriteFile(response, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "nonregular":
				if err := os.Mkdir(filepath.Join(root, "wire", "unexpected"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := openWire(root, w.plan, 4, 1<<20, base, time.Now); err == nil {
				t.Fatal("ambiguous wire journal accepted", fault)
			}
		})
	}
}

func TestCaptureNilBodyReceiptRetained(t *testing.T) {
	base := fakeTransport(func(*http.Request) (*http.Response, error) {
		header := make(http.Header)
		header.Set("ETag", "observed-header")
		return &http.Response{StatusCode: 503, Header: header}, nil
	})
	w, r, root := simpleWire(t, base, 2)
	if _, err := w.RoundTrip(r); err == nil {
		t.Fatal("missing body accepted")
	}
	var response wireResponse
	readJSON(t, filepath.Join(root, "wire", "000000000001.response.json"), &response)
	if response.HTTPStatus != 503 || response.ETag != "observed-header" || response.Complete {
		t.Fatal("known response lost", response)
	}
}

func TestCaptureWireBudgetClassification(t *testing.T) {
	calls := 0
	base := fakeTransport(func(*http.Request) (*http.Response, error) { calls++; return syntheticResponse([]byte("{}")), nil })
	w, r, _ := simpleWire(t, base, 1)
	if _, err := w.RoundTrip(r); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RoundTrip(r); !errors.Is(err, moex.ErrCandleBudget) || calls != 1 {
		t.Fatal("budget or attempt count incorrect", calls, err)
	}
}

func TestCaptureWrappedContextClassification(t *testing.T) {
	for _, item := range []struct {
		err  error
		code string
	}{{context.Canceled, "context_canceled"}, {context.DeadlineExceeded, "deadline_exceeded"}} {
		if got := transportCode(fmt.Errorf("wrapped: %w", item.err)); got != item.code {
			t.Fatal(got, item.code)
		}
	}
}

func TestCaptureInvalidInputDoesNotTouchStoreOrNetwork(t *testing.T) {
	for _, item := range []struct{ name, flag, value string }{{"ticker", "--ticker", "SBER/other"}, {"future", "--as-of", "2099-01-01T00:00:00Z"}, {"reverse", "--from", "2025-01-01T00:00:00Z"}, {"clock", "--from", "yesterday"}, {"interval", "--interval", "7"}, {"rate", "--rps", "NaN"}, {"budget", "--request-budget", "-1"}, {"code", "--code-id", "wrong"}} {
		t.Run(item.name, func(t *testing.T) {
			args, deps, trace := fixture(t, 2)
			args = replaceFlag(args, item.flag, item.value)
			if _, err := invoke(t, args, deps); err == nil {
				t.Fatal("bad input accepted")
			}
			if len(*trace) != 0 {
				t.Fatal("network reached")
			}
			if _, err := os.Stat(flagValue(args, "--directory")); !os.IsNotExist(err) {
				t.Fatal("invalid request created a store", err)
			}
		})
	}
}

type brokenBody struct{ done bool }

func (b *brokenBody) Read(p []byte) (int, error) {
	if b.done {
		return 0, io.ErrUnexpectedEOF
	}
	b.done = true
	return copy(p, []byte("{partial")), nil
}
func (*brokenBody) Close() error { return nil }

func TestCaptureRejectedResponsesRemainObservedOnly(t *testing.T) {
	for _, kind := range []string{"http", "json", "truncated", "empty", "oversized", "network"} {
		t.Run(kind, func(t *testing.T) {
			args, deps, trace := fixture(t, 2)
			deps.Transport = fakeTransport(func(*http.Request) (*http.Response, error) {
				*trace = append(*trace, 0)
				switch kind {
				case "http":
					r := syntheticResponse([]byte("unavailable"))
					r.StatusCode = 503
					return r, nil
				case "json":
					return syntheticResponse([]byte("not json")), nil
				case "truncated":
					return &http.Response{StatusCode: 200, Header: make(http.Header), Body: &brokenBody{}}, nil
				case "empty":
					return syntheticResponse(syntheticPage(0, 0)), nil
				case "oversized":
					return syntheticResponse(bytes.Repeat([]byte("x"), wireBodyMax+2)), nil
				default:
					return nil, fmt.Errorf("synthetic network failure")
				}
			})
			got, err := invoke(t, args, deps)
			if err == nil || got.StorageVerified || got.LiveApproved || len(*trace) != 1 {
				t.Fatal(kind, got, err)
			}
			var receipt wireResponse
			readJSON(t, filepath.Join(flagValue(args, "--directory"), "wire", "000000000001.response.json"), &receipt)
			if receipt.BodySHA256 != hash(receipt.Body) {
				t.Fatal("received bytes lost")
			}
			if kind == "empty" && got.Status != "COMPLETE_EMPTY" {
				t.Fatal(got)
			}
			if kind == "oversized" && len(receipt.Body) != wireBodyMax+1 {
				t.Fatal("unbounded/incorrect body", len(receipt.Body))
			}
		})
	}
}

func TestCaptureResumeRejectsChangedPlan(t *testing.T) {
	for _, kind := range []string{"clock", "ticker", "binary", "code", "budget", "no_resume", "missing_plan"} {
		t.Run(kind, func(t *testing.T) {
			args, deps, trace := fixture(t, 2)
			if _, err := invoke(t, args, deps); err != nil {
				t.Fatal(err)
			}
			before := len(*trace)
			if kind != "no_resume" {
				args = append(args, "--resume")
			}
			switch kind {
			case "clock":
				args = replaceFlag(args, "--as-of", "2024-01-11T23:59:59+03:00")
			case "ticker":
				args = replaceFlag(args, "--ticker", "GAZP")
			case "binary":
				deps.Binary = func() (string, error) { return hash([]byte("other binary")), nil }
			case "code":
				args = replaceFlag(args, "--code-id", hash([]byte("other source")))
			case "budget":
				args = replaceFlag(args, "--request-budget", "9")
			case "missing_plan":
				if err := os.Remove(filepath.Join(flagValue(args, "--directory"), "plan.json")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := invoke(t, args, deps); err == nil || len(*trace) != before {
				t.Fatal("changed plan admitted or network reached", kind, err)
			}
		})
	}
}

func TestCaptureStartOnlyReceiptSurvivesAndConsumesBudget(t *testing.T) {
	base := fakeTransport(func(*http.Request) (*http.Response, error) { return syntheticResponse([]byte("{}")), nil })
	w, r, root := simpleWire(t, base, 2)
	if _, err := w.RoundTrip(r); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "wire", "000000000001.response.json")); err != nil {
		t.Fatal(err)
	}
	again, err := openWire(root, w.plan, 2, 1<<20, base, time.Now)
	if err != nil || again.count != 1 || again.unknown != 1 {
		t.Fatal(again, err)
	}
	if _, err := again.RoundTrip(r); err != nil {
		t.Fatal(err)
	}
	if _, err := again.RoundTrip(r); !errors.Is(err, moex.ErrCandleBudget) {
		t.Fatal(err)
	}
	if third, err := openWire(root, w.plan, 2, 1<<20, base, time.Now); err != nil || third.count != 2 || third.unknown != 1 {
		t.Fatal(third, err)
	}
}

func TestCaptureWriterAndSymlinkRefuse(t *testing.T) {
	root := filepath.Join(t.TempDir(), "capture")
	release, err := writerLock(root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if other, err := writerLock(root); err == nil {
		other()
		t.Fatal("concurrent writer admitted")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if other, err := writerLock(link); err == nil {
		other()
		t.Fatal("directory link accepted")
	}
	file := filepath.Join(t.TempDir(), "file.json")
	if err := os.Symlink(filepath.Join(root, "writer.lock"), file); err != nil {
		t.Fatal(err)
	}
	if _, err := readFile(file, 1024); err == nil {
		t.Fatal("input link accepted")
	}
}

func TestCaptureMissingDependenciesRefuse(t *testing.T) {
	for _, kind := range []string{"clock", "binary", "transport", "context"} {
		t.Run(kind, func(t *testing.T) {
			args, deps, trace := fixture(t, 2)
			ctx := context.Background()
			switch kind {
			case "clock":
				deps.Now = nil
			case "binary":
				deps.Binary = nil
			case "transport":
				deps.Transport = nil
			case "context":
				ctx = nil
			}
			if err := run(ctx, args, io.Discard, io.Discard, deps); err == nil || len(*trace) != 0 {
				t.Fatal("missing dependency accepted", err)
			}
		})
	}
}

func TestCaptureResourceBoundaries(t *testing.T) {
	for _, kind := range []string{"attempts", "bytes", "rows"} {
		t.Run(kind, func(t *testing.T) {
			args, deps, trace := fixture(t, 4)
			if kind == "attempts" {
				args = replaceFlag(args, "--request-budget", "1")
			}
			if kind != "attempts" {
				path := filepath.Join(t.TempDir(), "resources.json")
				limits := map[string]any{}
				if kind == "rows" {
					limits["max_rows"] = 1
				} else {
					limits["max_input_bytes"] = 16
				}
				rewriteJSON(t, path, map[string]any{"catch_up_work": limits})
				args = replaceFlag(args, "--ai-config", path)
			}
			got, err := invoke(t, args, deps)
			if err == nil || got.Status != "DEFERRED" || got.StorageVerified || len(*trace) > 1 {
				t.Fatal(kind, got, len(*trace), err)
			}
			if kind == "attempts" {
				_, err := invoke(t, append(args, "--resume"), deps)
				if err == nil || len(*trace) != 1 {
					t.Fatal("lifetime attempt budget reset", err, len(*trace))
				}
			}
		})
	}
}

func TestCaptureRefusesIntradayBoundsAndRestrictedNames(t *testing.T) {
	for _, item := range []struct{ flag, value string }{{"--from", "2024-01-10T10:00:00+03:00"}, {"--as-of", "2024-01-10T10:59:59+03:00"}} {
		args, deps, trace := fixture(t, 2)
		if _, err := invoke(t, replaceFlag(args, item.flag, item.value), deps); err == nil || len(*trace) != 0 {
			t.Fatal("calendar-date query mislabeled as intraday", err)
		}
	}
	// Lexical rejection only: never create or inspect any sensitive path.
	for _, name := range []string{".env", ".env.test", ".idea", ".private", "Library"} {
		if _, err := lexicalPath(filepath.Join("/private/tmp/synthetic-not-created", name, "file")); err == nil {
			t.Fatal("restricted lexical path accepted", name)
		}
	}
}

func TestCapturePublicTransportRefusesOtherDestinations(t *testing.T) {
	calls := 0
	base := fakeTransport(func(*http.Request) (*http.Response, error) { calls++; return syntheticResponse([]byte("{}")), nil })
	w, _, _ := simpleWire(t, base, 3)
	for _, raw := range []string{"http://iss.moex.com/iss/test", "https://example.com/test", "https://user:pass@iss.moex.com/iss/test", "https://iss.moex.com:443/iss/test"} {
		r, err := http.NewRequest("GET", raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.RoundTrip(r); err == nil {
			t.Fatal("other destination accepted")
		}
	}
	r, _ := http.NewRequest("GET", "https://iss.moex.com/iss/test", nil)
	r.Header.Set("Authorization", "synthetic")
	if _, err := w.RoundTrip(r); err == nil || calls != 0 || w.count != 0 {
		t.Fatal("credential-bearing request admitted")
	}
}

func TestCaptureProcessDeathHelper(t *testing.T) {
	root := os.Getenv("HSD1_CRASH_ROOT")
	if root == "" {
		t.Skip("explicit subprocess helper; executed by parent")
	}
	args, deps, _ := fixture(t, 2)
	args = replaceFlag(args, "--directory", root)
	deps.Transport = fakeTransport(func(*http.Request) (*http.Response, error) { os.Exit(73); return nil, nil })
	_ = run(context.Background(), args, io.Discard, io.Discard, deps)
	t.Fatal("child failed to stop during transport")
}

func TestCaptureActualProcessDeathResumesUnknownAttempt(t *testing.T) {
	args, deps, trace := fixture(t, 2)
	root := flagValue(args, "--directory")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCaptureProcessDeathHelper$")
	cmd.Env = []string{"TMPDIR=/private/tmp", "HSD1_CRASH_ROOT=" + root}
	raw, err := cmd.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 73 {
		t.Fatal("expected actual exit73", err, string(raw))
	}
	if _, err := os.Stat(filepath.Join(root, "wire", "000000000001.start.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "wire", "000000000001.response.json")); !os.IsNotExist(err) {
		t.Fatal("interrupted response invented", err)
	}
	got, err := invoke(t, append(args, "--resume"), deps)
	if err != nil || !got.StorageVerified || got.UnknownWireOutcomes != 1 || got.TotalWireAttempts != 3 || len(*trace) != 2 {
		t.Fatal(got, err)
	}
}

func TestCaptureMissingWireJournalCannotResetBudget(t *testing.T) {
	args, deps, trace := fixture(t, 2)
	if _, err := invoke(t, args, deps); err != nil {
		t.Fatal(err)
	}
	before := len(*trace)
	root := flagValue(args, "--directory")
	for _, sequence := range []int{1, 2} {
		for _, suffix := range []string{"start", "response"} {
			if err := os.Remove(filepath.Join(root, "wire", fmt.Sprintf("%012d.%s.json", sequence, suffix))); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Remove(filepath.Join(root, "wire")); err != nil {
		t.Fatal(err)
	}
	if got, err := invoke(t, append(args, "--resume"), deps); err == nil || got.StorageVerified || len(*trace) != before {
		t.Fatal("missing journal reset lifetime budget or admitted data", got, err)
	}
}

func TestCapturePageNeedsExactSuccessfulWireReceipt(t *testing.T) {
	w, _, _ := simpleWire(t, fakeTransport(func(*http.Request) (*http.Response, error) { return syntheticResponse([]byte("{}")), nil }), 3)
	page, _ := json.Marshal(map[string]any{"Response": []byte("unobserved")})
	if err := w.verifyPageReceipt("data/pages/000000000001.json", page); err == nil {
		t.Fatal("unobserved page admitted")
	}
}
