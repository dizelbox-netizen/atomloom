package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestIndependentStudioBoundaryZeroDispatch(t *testing.T) {
	const callerSecret = "synthetic-input-private-89012"
	const sourceSecret = "synthetic-source-private-94566"
	var calls atomic.Int64
	var registry al.Registry
	err := registry.Register(al.Func{
		Descriptor: al.Spec{
			Name: "fixture.boundary", Version: "1.0.0",
			Inputs: al.Ports{"counter": al.Int, "caller": al.String},
			Output: al.Int, Effect: al.Pure,
		},
		Apply: func(_ context.Context, args al.Inputs) (any, error) {
			calls.Add(1)
			return args["counter"].(int64) + 1, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	for _, n := range []int{64, 65, 128, 129} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			var b strings.Builder
			fmt.Fprintln(&b, "loom 1;\nformula boundary;\n# "+sourceSecret+"\ninput caller: string;")
			counter := "0"
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "let n%d = fixture.boundary@1.0.0(counter = %s, caller = $inputs.caller);\n", i, counter)
				counter = fmt.Sprintf("$steps.n%d", i)
			}
			fmt.Fprintf(&b, "output terminal = %s;\n", counter)
			source := b.String()
			parsed, err := textdsl.Parse([]byte(source))
			if err != nil {
				t.Fatal(err)
			}
			pure, err := (al.Compiler{Atoms: registry.Snapshot()}).Compile(parsed)
			if err != nil {
				t.Fatal(err)
			}
			type tc struct {
				name  string
				exec  bool
				extra al.Inputs
				limit int
			}
			for _, test := range []tc{
				{"ordinary", true, nil, 128},
				{"inspect", false, nil, 128},
				{"all_values", true, al.Inputs{"step_values": true}, 64},
				{"selected_value", true, al.Inputs{"step_detail": al.Inputs{"id": "n0", "expected_plan": pure.Hash()}}, 64},
			} {
				t.Run(test.name, func(t *testing.T) {
					req := al.Inputs{"formula": source, "inputs": fmt.Sprintf(`{"caller":%q}`, callerSecret), "execute": test.exec}
					for key, val := range test.extra {
						req[key] = val
					}
					jsonReq, err := json.Marshal(req)
					if err != nil {
						t.Fatal(err)
					}
					r := httptest.NewRequest("POST", "http://127.0.0.1/api/preview", bytes.NewReader(jsonReq))
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Origin", "http://127.0.0.1")
					w := httptest.NewRecorder()
					calls.Store(0)
					wb.ServeHTTP(w, r)
					if n <= test.limit {
						want := int64(0)
						if test.exec {
							want = int64(n)
						}
						if w.Code != 200 || calls.Load() != want {
							t.Fatalf("wanted success and %d calls, got %d calls and HTTP %d", want, calls.Load(), w.Code)
						}
						return
					}
					if w.Code != 422 || calls.Load() != 0 || !strings.Contains(w.Body.String(), `"code":"limit"`) {
						t.Fatalf("wanted limit with zero calls, got %d calls and HTTP %d: %s", calls.Load(), w.Code, w.Body)
					}
					var details map[string]json.RawMessage
					if json.Unmarshal(w.Body.Bytes(), &details) != nil {
						t.Fatal(w.Body)
					}
					for key := range details {
						if key != "error" && key != "location" {
							t.Fatalf("partial output: %s", key)
						}
					}
					if strings.Contains(w.Body.String(), callerSecret) || strings.Contains(w.Body.String(), sourceSecret) {
						t.Fatal("refusal disclosed source or caller input")
					}
				})
			}
		})
	}
}
