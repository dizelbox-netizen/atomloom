package studio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const traceParallelSource = `loom 1; formula branch-proof; input text:string;
parallel pair workers %d first trace.main@1.0.0 case alt = trace.alt@1.0.0(text=$inputs.text);
output result=$steps.pair;`

func traceRequest(t *testing.T, ctx context.Context, url, formula, inputs string, traced bool) *http.Request {
	t.Helper()
	m := al.Inputs{"formula": formula, "inputs": inputs, "execute": true}
	if traced {
		m["parallel_trace"] = previewParallelTraceScope
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url+"/api/preview-stream", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return req
}

func readParallelLine(t *testing.T, reader *bufio.Reader) al.Inputs {
	t.Helper()
	raw, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(al.Inputs)
}

func waitParallelEntry(t *testing.T, ctx context.Context, entered <-chan string) string {
	t.Helper()
	select {
	case branch := <-entered:
		return branch
	case <-ctx.Done():
		t.Fatal("actual handler did not enter")
		return ""
	}
}

func heldParallelAtoms(t *testing.T, entered chan<- string, releases map[string]chan struct{}, returned chan<- string) al.Snapshot {
	t.Helper()
	r := new(al.Registry)
	for _, name := range []string{"main", "alt"} {
		err := r.Register(al.Func{
			Descriptor: al.Spec{Name: "trace." + name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				entered <- name
				select {
				case <-ctx.Done():
					return nil, al.Reject(al.Canceled)
				case <-releases[name]:
					if returned != nil {
						returned <- name
					}
					return in["text"], nil
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot()
}

func TestPreviewParallelStreamActualOverlapAndSerialControl(t *testing.T) {
	var reference string
	for _, workers := range []int{2, 1} {
		t.Run(fmt.Sprintf("workers%d", workers), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			entered := make(chan string, 2)
			releases := map[string]chan struct{}{"main": make(chan struct{}), "alt": make(chan struct{})}
			wb := &local{snapshot: heldParallelAtoms(t, entered, releases, nil), slots: make(chan struct{}, 1)}
			server := httptest.NewServer(wb)
			defer server.Close()
			req := traceRequest(t, ctx, server.URL, fmt.Sprintf(traceParallelSource, workers), `{"text":"private-value"}`, true)
			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != 200 {
				t.Fatal(response.Status)
			}
			reader := bufio.NewReader(response.Body)
			begin := readParallelLine(t, reader)
			run := begin["run_id"]
			if begin["type"] != "parallel_trace_begin" || len(begin) != 2 || len(run.(string)) != 32 {
				t.Fatal(begin)
			}
			group := readParallelLine(t, reader)
			if group["type"] != "parallel_group" || group["run_id"] != run ||
				!reflect.DeepEqual(group["path"], []any{"pair"}) || !reflect.DeepEqual(group["branches"], []any{"alt", "main"}) {
				t.Fatal(group)
			}
			seq, lastNS := int64(1), int64(-1)
			starts, ends := map[string]int64{}, map[string]int64{}
			record := func(event al.Inputs) {
				t.Helper()
				seq++
				if event["run_id"] != run || event["seq"] != seq || event["group"] != group["group"] {
					t.Fatal("not this actual group", event)
				}
				ns := event["ns"].(int64)
				if ns < lastNS || ns < 0 {
					t.Fatal("not a monotonic clock", event)
				}
				lastNS = ns
				branch := event["branch"].(string)
				switch event["type"] {
				case "parallel_start":
					if _, exists := starts[branch]; exists {
						t.Fatal("duplicate start", event)
					}
					starts[branch] = ns
				case "parallel_end":
					if start, present := starts[branch]; !present || ns < start || event["ok"] != true {
						t.Fatal("unpaired end", event)
					}
					ends[branch] = ns
				default:
					t.Fatal("unexpected branch event", event)
				}
			}
			first := waitParallelEntry(t, ctx, entered)
			event := readParallelLine(t, reader)
			if event["type"] != "parallel_start" {
				t.Fatal(event)
			}
			record(event)
			if workers == 2 {
				second := waitParallelEntry(t, ctx, entered)
				if first == second {
					t.Fatal("one handler entered twice")
				}
				// Both real handlers are blocked. Both starts must have been
				// streamed before either handler is allowed to return.
				event = readParallelLine(t, reader)
				if event["type"] != "parallel_start" {
					t.Fatal("second real start not visible while held", event)
				}
				record(event)
				close(releases[first])
				close(releases[second])
			} else {
				if first != "alt" || event["branch"] != first {
					t.Fatal("workers1 did not select sorted first target", first, event)
				}
				close(releases[first])
				second := waitParallelEntry(t, ctx, entered)
				if second == first {
					t.Fatal("duplicate entry")
				}
				event = readParallelLine(t, reader)
				if event["type"] != "parallel_end" || event["branch"] != first {
					t.Fatal("first branch did not end before serial second", event)
				}
				record(event)
				event = readParallelLine(t, reader)
				if event["type"] != "parallel_start" || event["branch"] != second {
					t.Fatal("second branch start absent", event)
				}
				record(event)
				close(releases[second])
			}
			var terminal al.Inputs
			completed := 0
			for terminal == nil {
				event = readParallelLine(t, reader)
				switch event["type"] {
				case "completed":
					if event["id"] != "pair" {
						t.Fatal(event)
					}
					completed++
				case "result":
					terminal = event
				default:
					record(event)
				}
			}
			if _, err := reader.ReadBytes('\n'); err != io.EOF {
				t.Fatal("unexpected event after terminal", err)
			}
			if len(starts) != 2 || len(ends) != 2 || completed != 1 || terminal["truncated"] != false ||
				!reflect.DeepEqual(terminal["parallel_trace"], al.Inputs{"run_id": run, "events": int64(5), "complete": true, "truncated": false}) {
				t.Fatal(starts, ends, completed, terminal)
			}
			overlap := max(starts["main"], starts["alt"]) < min(ends["main"], ends["alt"])
			if overlap != (workers == 2) {
				t.Fatal("actual intervals disagree with held handlers", starts, ends)
			}
			t.Logf("observed half-open branch intervals (monotonic ns): alt=[%d,%d), main=[%d,%d), overlap=%t, both exact starts before release for workers2", starts["alt"], ends["alt"], starts["main"], ends["main"], overlap)
			output := terminal["result"].(al.Inputs)["outputs"].(string)
			if workers == 2 {
				reference = output
			} else if output != reference {
				t.Fatal("serial control changed final result", output, reference)
			}
		})
	}
}

// A blocked HTTP writer must not stop actual branch entry/return. The writer
// is released only after both native handlers have executed.
type heldParallelFlush struct {
	*httptest.ResponseRecorder
	enter   chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *heldParallelFlush) Flush() {
	w.once.Do(func() { close(w.enter); <-w.release })
	w.ResponseRecorder.Flush()
}

func TestPreviewParallelStreamWriterDoesNotHoldBranches(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered, returned := make(chan string, 2), make(chan string, 2)
	releases := map[string]chan struct{}{"main": make(chan struct{}), "alt": make(chan struct{})}
	wb := &local{snapshot: heldParallelAtoms(t, entered, releases, returned), slots: make(chan struct{}, 1)}
	w := &heldParallelFlush{ResponseRecorder: httptest.NewRecorder(), enter: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(w.release) })
	done := make(chan struct{})
	req := traceRequest(t, ctx, "http://127.0.0.1", fmt.Sprintf(traceParallelSource, 2), `{"text":"v"}`, true)
	go func() {
		defer close(done)
		wb.ServeHTTP(w, req)
	}()
	select {
	case <-w.enter:
	case <-ctx.Done():
		t.Fatal("writer did not start")
	}
	first := waitParallelEntry(t, ctx, entered)
	second := waitParallelEntry(t, ctx, entered)
	if first == second {
		t.Fatal("missing distinct branch")
	}
	close(releases[first])
	close(releases[second])
	waitParallelEntry(t, ctx, returned)
	waitParallelEntry(t, ctx, returned)
	releaseOnce.Do(func() { close(w.release) })
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("writer did not drain")
	}
	if !strings.Contains(w.Body.String(), `"complete":true`) {
		t.Fatal("missing successful trace receipt")
	}
}

func TestPreviewParallelNestedInstancesAndTruncatedMetadataPreserveResult(t *testing.T) {
	r := new(al.Registry)
	var calls atomic.Int64
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: "trace.echo_item", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.String, Effect: al.Pure},
		Apply: func(context.Context, al.Inputs) (any, error) { calls.Add(1); return "ok", nil }}); err != nil {
		t.Fatal(err)
	}
	source := `loom bundle 1;
def local.child@1.0.0 {loom 1; formula child; input item:object;
  parallel inner workers 1 first trace.echo_item@1.0.0 case second=trace.echo_item@1.0.0(item=$inputs.item);
  output value=$steps.inner;}
def local.parent@1.0.0 {loom 1; formula parent; input rows:records;
  map repeated workers 1 batch 128 then local.child@1.0.0(items=$inputs.rows);
  output result=$steps.repeated;}
entry {loom 1; formula root; input rows:records;
  parallel outer workers 2 first local.parent@1.0.0 case other=local.parent@1.0.0(rows=$inputs.rows);
  output result=$steps.outer;}`
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	for _, n := range []int{2, 128} {
		rows := make([]any, n)
		for i := range rows {
			rows[i] = al.Inputs{"id": fmt.Sprintf("private-canary-%d", i)}
		}
		raw, _ := json.Marshal(al.Inputs{"rows": rows})
		w := httptest.NewRecorder()
		before := calls.Load()
		wb.ServeHTTP(w, traceRequest(t, t.Context(), "http://127.0.0.1", source, string(raw), true))
		if w.Code != 200 || calls.Load() != before+int64(4*n) {
			t.Fatal(w.Code, calls.Load())
		}
		var terminal al.Inputs
		groups := map[int64]al.Inputs{}
		events, completed := 0, 0
		for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
			v, err := al.Decode([]byte(line))
			if err != nil {
				t.Fatal(err)
			}
			e := v.(al.Inputs)
			switch e["type"] {
			case "parallel_group":
				groups[e["group"].(int64)] = e
				events++
				if strings.Contains(line, "private-canary") {
					t.Fatal("input-derived identity leaked")
				}
			case "parallel_start", "parallel_end":
				events++
				if strings.Contains(line, "private-canary") {
					t.Fatal("input-derived identity leaked")
				}
			case "completed":
				completed++
			case "result":
				terminal = e
			}
		}
		if terminal == nil || completed != 1 || terminal["truncated"] != false {
			t.Fatal("lost ordinary result/completion")
		}
		trace := terminal["parallel_trace"].(al.Inputs)
		if trace["events"] != int64(events) || events > al.PreviewParallelTraceMaxEvents {
			t.Fatal(trace, events)
		}
		if n == 2 {
			if trace["complete"] != true || trace["truncated"] != false || len(groups) != 5 {
				t.Fatal(trace, groups)
			}
			parents := map[string]int{}
			for id, g := range groups {
				if id == 1 {
					continue
				}
				if g["parent_group"] != int64(1) || !reflect.DeepEqual(g["path"], []any{"outer", "repeated", "inner"}) {
					t.Fatal(g)
				}
				parents[g["parent_branch"].(string)]++
			}
			if !reflect.DeepEqual(parents, map[string]int{"main": 2, "other": 2}) {
				t.Fatal(parents)
			}
		} else if trace["complete"] != false || trace["truncated"] != true {
			t.Fatal("cap did not declare missing metadata", trace)
		}
		ordinary := httptest.NewRecorder()
		wb.ServeHTTP(ordinary, traceRequest(t, t.Context(), "http://127.0.0.1", source, string(raw), false))
		lines := strings.Split(strings.TrimSpace(ordinary.Body.String()), "\n")
		v, err := al.Decode([]byte(lines[len(lines)-1]))
		if err != nil || !reflect.DeepEqual(v.(al.Inputs)["result"], terminal["result"]) {
			t.Fatal("branch metadata changed ordinary output", err)
		}
		t.Logf("repeated parent/child groups with %d items: %d recorded groups, %d events, complete=%v, truncated=%v, ordinary result exact", n, len(groups), events, trace["complete"], trace["truncated"])
	}
}

func TestPreviewParallelStreamCancellationAndInvalidOptIn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := new(al.Registry)
	entered, stopped := make(chan string, 2), make(chan string, 2)
	for _, name := range []string{"alt", "main"} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: "trace." + name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
			Apply: func(ctx context.Context, _ al.Inputs) (any, error) {
				entered <- name
				<-ctx.Done()
				stopped <- name
				return nil, al.Reject(al.Canceled)
			}})
		if err != nil {
			t.Fatal(err)
		}
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	// New trace is opt-in on the actual stream only, not Inspect, ordinary
	// preview or a mixture with another execution/inspection profile.
	for _, tc := range []struct {
		path string
		m    al.Inputs
	}{
		{"/api/preview", al.Inputs{"formula": fmt.Sprintf(traceParallelSource, 2), "inputs": `{"text":"v"}`, "execute": true, "parallel_trace": previewParallelTraceScope}},
		{"/api/preview-stream", al.Inputs{"formula": fmt.Sprintf(traceParallelSource, 2), "inputs": `{"text":"v"}`, "execute": false, "parallel_trace": previewParallelTraceScope}},
		{"/api/preview-stream", al.Inputs{"formula": fmt.Sprintf(traceParallelSource, 2), "inputs": `{"text":"v"}`, "execute": true, "parallel_trace": "unknown"}},
		{"/api/preview-stream", al.Inputs{"formula": fmt.Sprintf(traceParallelSource, 2), "inputs": `{"text":"v"}`, "execute": true, "parallel_trace": previewParallelTraceScope, "trace": "top_level"}},
	} {
		b, _ := json.Marshal(tc.m)
		req := httptest.NewRequest("POST", "http://127.0.0.1"+tc.path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != 400 || len(entered) != 0 {
			t.Fatal("invalid opt-in dispatched", w.Code, w.Body.String())
		}
	}
	server := httptest.NewServer(wb)
	defer server.Close()
	req := traceRequest(t, ctx, server.URL, fmt.Sprintf(traceParallelSource, 2), `{"text":"v"}`, true)
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if e := readParallelLine(t, reader); e["type"] != "parallel_trace_begin" {
		t.Fatal(e)
	}
	if e := readParallelLine(t, reader); e["type"] != "parallel_group" {
		t.Fatal(e)
	}
	waitParallelEntry(t, ctx, entered)
	waitParallelEntry(t, ctx, entered)
	for i := 0; i < 2; i++ {
		if e := readParallelLine(t, reader); e["type"] != "parallel_start" {
			t.Fatal(e)
		}
	}
	cancel()
	for i := 0; i < 2; i++ {
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("actual handler ignored canceled stream")
		}
	}
}
