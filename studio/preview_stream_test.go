package studio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPreviewStreamFlushesBeforeTerminal(t *testing.T) {
	for _, mode := range []string{"success", "failure", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			r := new(al.Registry)
			var calls atomic.Int64
			release := make(chan struct{})
			entered, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
			for _, op := range []string{"echo", "wait"} {
				err := r.Register(al.Func{
					Descriptor: al.Spec{Name: "stream." + op, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
					Apply: func(ctx context.Context, in al.Inputs) (any, error) {
						calls.Add(1)
						if op == "wait" {
							entered <- struct{}{}
							select {
							case <-ctx.Done():
								stopped <- struct{}{}
								return nil, al.Reject(al.Canceled)
							case <-release:
								if mode == "failure" {
									return nil, al.Reject(al.Failed)
								}
							}
						}
						return in["text"], nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 2)}
			server := httptest.NewServer(wb)
			defer server.Close()
			const f = `{"schema":1,"name":"wait-proof","inputs":{"text":"string"},"steps":[{"id":"first","use":"stream.echo@1.0.0","with":{"text":{"ref":"inputs.text"}}},{"id":"gated","use":"stream.wait@1.0.0","with":{"text":{"ref":"steps.first"}}}],"outputs":{"result":{"ref":"steps.gated"}}}`
			body, _ := json.Marshal(al.Inputs{"formula": f, "inputs": `{"text":"private-value"}`, "execute": true})
			req, err := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/preview-stream", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/x-ndjson") {
				t.Fatal(response.StatusCode, response.Header)
			}
			reader := bufio.NewReader(response.Body)
			line := func() string {
				t.Helper()
				v, err := reader.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			// The second step cannot finish unless this test closes release.
			// Receiving the first event before release proves real flushing.
			const first = "{\"id\":\"first\",\"output_kind\":\"string\",\"state\":\"completed\",\"type\":\"completed\"}\n"
			if got := line(); got != first {
				t.Fatal(got)
			}
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("second step was never entered")
			}
			if mode == "canceled" {
				cancel()
				select {
				case <-stopped:
				case <-time.After(time.Second):
					t.Fatal("aborting the HTTP request did not cancel the blocked operation")
				}
				return
			}
			close(release)
			last := line()
			if mode == "success" {
				if !strings.Contains(last, `"id":"gated"`) || strings.Contains(last, "private-value") {
					t.Fatal(last)
				}
				last = line()
				if !strings.Contains(last, `"type":"result","truncated":false`) || !strings.Contains(last, "private-value") {
					t.Fatal(last)
				}
			} else if strings.Contains(last, "private-value") || strings.Contains(last, "gated") ||
				!strings.Contains(last, `"type":"error"`) || !strings.Contains(last, `"code":"failed"`) {
				t.Fatal(last)
			}
			if calls.Load() != 2 {
				t.Fatal("not one execution", calls.Load())
			}
		})
	}
}

func TestPreviewStreamDeclaresOmittedProgressAndRedactsTerminal(t *testing.T) {
	resp := httptest.NewRecorder()
	s := startPreviewStream(resp, func() {})
	s.bytes = previewStreamMetadataMax
	onStep := s.observer([]stepView{{ID: "first", Output: al.String}})
	onStep("first", 1, 1)
	s.finish(al.Inputs{"outputs": "{}"})
	if got := resp.Body.String(); !strings.Contains(got, `"type":"result","truncated":true`) || strings.Contains(got, "first") {
		t.Fatal(got)
	}
	resp = httptest.NewRecorder()
	s = startPreviewStream(resp, func() {})
	s.finish(al.Inputs{"outputs": strings.Repeat("x", maxResponse)})
	if got := resp.Body.String(); !strings.Contains(got, `"type":"error"`) || !strings.Contains(got, `"code":"limit"`) ||
		strings.Contains(got, "xxxx") {
		t.Fatal(got)
	}
}
