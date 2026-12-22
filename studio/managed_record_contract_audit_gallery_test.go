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
	fixture "github.com/dizelbox-netizen/atomloom/examples/record-contract-audit"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedRecordContractAudit(t *testing.T) {
	const id = "record-contract-audit"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_record_contract") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Проверить поля и суммы записей" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["presence"] != "object" || ports["arithmetic"] != "object" {
		t.Fatal("Inspect must show both typed outputs without executing")
	}
	operations := make(map[string]bool)
	for _, step := range steps {
		operation, ok := step.(al.Inputs)["operation"].(string)
		if !ok {
			t.Fatal("missing compiled operation")
		}
		operations[operation] = true
	}
	if !operations["quality.audit_presence_rules@1.0.0"] || !operations["quality.audit_int_relations@1.0.0"] {
		t.Fatal("Inspect must show both explicit operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	if strings.Contains(raw, "fixture-only-note") || strings.Contains(raw, "source_time") {
		t.Fatal("contract report echoed source values or names")
	}
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"presence":{"row_count":3,"rule_count":3,"checked":9,"failed_rows":2,"failed_checks":4,"truncated":true,"issues":[{"row":2,"rule":1,"status":"required_absent"},{"row":2,"rule":2,"status":"choice_count"},{"row":2,"rule":3,"status":"partial_group"}]},"arithmetic":{"row_count":3,"rule_count":2,"checked":6,"failed_rows":2,"failed_checks":4,"truncated":true,"issues":[{"row":2,"rule":1,"status":"false_relation"},{"row":2,"rule":2,"status":"false_relation"},{"row":3,"rule":1,"status":"missing_operand"}]}}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong exact capped ordinal contract receipts: %v / %v", err, err2)
	}
}
