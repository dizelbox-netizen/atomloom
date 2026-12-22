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
	fixture "github.com/dizelbox-netizen/atomloom/examples/portable-path-audit"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedPortablePathAudit(t *testing.T) {
	const id = "portable-path-audit"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_artifact_names") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Проверить имена файлов в двух списках" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["before_review"] != "object" || ports["after_review"] != "object" {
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
	if len(operations) != 1 || !operations["quality.audit_portable_paths@1.0.0"] {
		t.Fatal("Inspect must show both explicit operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	if strings.Contains(raw, "Data/A.csv") || strings.Contains(raw, "Elsewhere") {
		t.Fatal("path report echoed raw path names")
	}
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"before_review":{"entries":5,"duplicate_pairs":1,"case_alias_pairs":4,"file_ancestor_pairs":1,"truncated":true,"witnesses":[{"first":1,"second":2,"status":"case_alias"},{"first":1,"second":3,"status":"duplicate_path"},{"first":2,"second":3,"status":"case_alias"},{"first":1,"second":4,"status":"case_alias"}]},"after_review":{"entries":4,"duplicate_pairs":0,"case_alias_pairs":0,"file_ancestor_pairs":0,"truncated":false,"witnesses":[]}}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong exact capped ordinal contract receipts: %v / %v", err, err2)
	}
}
