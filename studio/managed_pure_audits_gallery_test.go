//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedPureAudits(t *testing.T) {
	cases := []struct {
		id, label, operation string
		inputs               al.Inputs
	}{
		{
			id:        "keyed-interval-audit",
			label:     "Проверить интервалы по ресурсам",
			operation: "quality.audit_keyed_intervals_int@1.0.0",
			inputs: al.Inputs{
				"rows": "records", "key_field": "string", "key_kind": "string", "witness_limit": "int64",
			},
		},
		{
			id:        "paired-classification-transitions",
			label:     "Сравнить решения двух классификаторов",
			operation: "metrics.paired_classification_transitions@1.0.0",
			inputs:    al.Inputs{"classes": "array", "rows": "records", "witness_limit": "int64"},
		},
		{
			id:        "bipartite-candidate-audit",
			label:     "Проверить кандидатов на сопоставление",
			operation: "quality.audit_bipartite_candidates@1.0.0",
			inputs:    al.Inputs{"left": "array", "right": "array", "edges": "records", "witness_limit": "int64"},
		},
		{
			id:        "partition-isolation",
			label:     "Проверить пересечения между выборками",
			operation: "quality.audit_partition_isolation@1.0.0",
			inputs:    al.Inputs{"partitions": "array", "rows": "records", "witness_limit": "int64"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			read := func(name string) []byte {
				t.Helper()
				data, err := os.ReadFile(filepath.Join("..", "examples", tc.id, name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			post := func(wb *local, path string, body al.Inputs) al.Inputs {
				t.Helper()
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://127.0.0.1:7071")
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				reply := httptest.NewRecorder()
				wb.ServeHTTP(reply, req)
				obj, err := al.Decode(reply.Body.Bytes())
				decoded, ok := obj.(al.Inputs)
				if reply.Code != http.StatusOK || err != nil || !ok {
					t.Fatalf("Studio route failed: status %d, decode %v", reply.Code, err)
				}
				return decoded
			}

			source, sample := string(read("flow.loom")), string(read("input.json"))
			inert := &local{slots: make(chan struct{}, 1)}
			page := httptest.NewRecorder()
			inert.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
			_, boot, marker := strings.Cut(page.Body.String(), `<script id="embedded-example-data" type="application/json">`)
			boot, _, closed := strings.Cut(boot, "</script>")
			if page.Code != http.StatusOK || !marker || !closed || strings.Contains(boot, tc.id) {
				t.Fatal("managed audit must not enter the boot payload")
			}
			metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": tc.id})
			items, ok := metadata["items"].([]any)
			if !ok || len(items) != 1 || metadata["next_cursor"] != nil {
				t.Fatal("expected one bounded metadata item")
			}
			meta, ok := items[0].(al.Inputs)
			if !ok || len(meta) != 5 || meta["id"] != tc.id || meta["format"] != "loom" ||
				meta["label"] != tc.label || meta["formula"] != nil || meta["inputs"] != nil {
				t.Fatal("wrong metadata-only listing")
			}
			loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": tc.id})
			itemMeta, ok := loaded["meta"].(al.Inputs)
			if len(loaded) != 4 || !ok || itemMeta["format"] != "loom" || itemMeta["label"] != tc.label ||
				loaded["id"] != tc.id || loaded["formula"] != source || loaded["inputs"] != sample {
				t.Fatal("wrong exact editable fixture")
			}

			snapshot := std.Registry().Snapshot()
			spec, found := snapshot.Lookup(tc.operation)
			if !found || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
				t.Fatal("the stock operation must be pure and capability-free")
			}
			runner := &local{snapshot: snapshot, slots: make(chan struct{}, 1)}
			inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
			graph, graphOK := inspect["graph"].(al.Inputs)
			steps, stepsOK := graph["steps"].([]any)
			pin, pinOK := inspect["hash"].(string)
			if inspect["outputs"] != nil || !graphOK || !stepsOK || len(steps) != 1 || !pinOK || len(pin) != 64 ||
				!reflect.DeepEqual(graph["inputs"], tc.inputs) ||
				!reflect.DeepEqual(graph["outputs"], al.Inputs{"audit": "object"}) {
				t.Fatal("Inspect must expose typed ports without executing")
			}
			step, ok := steps[0].(al.Inputs)
			if !ok || step["operation"] != tc.operation {
				t.Fatal("Inspect must expose the exact versioned stock operation")
			}
			portable, err := (al.Compiler{Atoms: snapshot}).CompileJSON(read("flow.loom.json"))
			if err != nil || portable.Hash() != pin {
				t.Fatalf("portable compile-only plan does not match Inspect: %v", err)
			}

			run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
			out, ok := run["outputs"].(string)
			if !ok || run["hash"] != pin {
				t.Fatal("Preview did not return results from the inspected plan")
			}
			got, gotErr := al.Decode([]byte(out))
			want, wantErr := al.Decode(read("expected.json"))
			if gotErr != nil || wantErr != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("Preview differs from independent fixture: decode errors %v / %v", gotErr, wantErr)
			}
		})
	}
}
