//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/saved-sequence-reconciliation"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedSavedSequenceReconciliation(t *testing.T) {
	const id = "saved-sequence-reconciliation"
	source, sample := fixture.Fixture()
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
		if reply.Code != 200 || err != nil {
			t.Fatalf("managed route failed: %d %v", reply.Code, err)
		}
		return obj.(al.Inputs)
	}
	inert := &local{slots: make(chan struct{}, 1)}
	page := httptest.NewRecorder()
	inert.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	_, boot, marker := strings.Cut(page.Body.String(), `<script id="embedded-example-data" type="application/json">`)
	boot, _, closed := strings.Cut(boot, "</script>")
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "reconcile_saved_event_sequences") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Сверить две копии журнала событий" || meta["formula"] != nil || meta["inputs"] != nil {
		t.Fatal("managed discovery must be metadata only")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong exact lazy-loaded fixture")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ports := graph["outputs"].(al.Inputs)
	if inspect["outputs"] != nil || len(steps) != 1 || ports["report"] != "object" ||
		steps[0].(al.Inputs)["operation"] != "records.audit_sequence_reconciliation@1.0.0" {
		t.Fatal("Inspect must show the explicit sequence audit without executing")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	if strings.Contains(raw, "fixture-only-left") || strings.Contains(raw, "fixture-only-right") || strings.Contains(raw, "9007199254740993") {
		t.Fatal("audit echoed input payload")
	}
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"report":{"same":1,"changed":3,"left_only":1,"right_only":1,"truncated":true,"witnesses":[{"sequence":-1,"status":"left_only"},{"sequence":0,"status":"changed"},{"sequence":1,"status":"right_only"}]}}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong sequence counts, bounded witnesses or order: %v / %v", err, err2)
	}
}
