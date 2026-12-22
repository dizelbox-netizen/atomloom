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
	fixture "github.com/dizelbox-netizen/atomloom/examples/labeled-interval-coalescing"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedLabeledIntervalCoalescing(t *testing.T) {
	const id = "labeled-interval-coalescing"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_service_windows") || strings.Contains(boot, "b-extreme-earlier") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Объединить интервалы и сохранить их ID" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["overlap_only"] != "records" || ports["include_touching"] != "records" {
		t.Fatal("Inspect must show two typed outputs without executing")
	}
	for _, raw := range steps {
		if raw.(al.Inputs)["operation"] != "time.coalesce_labeled_intervals@1.0.0" {
			t.Fatal("Inspect must show both explicit uses of the reviewed atom")
		}
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	got, err := al.Decode([]byte(run["outputs"].(string)))
	want, err2 := al.Decode([]byte(`{"overlap_only":[{"group":"line-a","start":0,"end":12,"members":["a-tie-1","a-tie-2","a-bridge"]},{"group":"line-a","start":12,"end":16,"members":["a-late"]},{"group":"line-a","start":17,"end":19,"members":["a-gap"]},{"group":"line-b","start":-9223372036854775808,"end":0,"members":["b-extreme-earlier"]},{"group":"line-b","start":0,"end":9223372036854775807,"members":["b-extreme-later"]},{"group":"Line-a","start":7,"end":18,"members":["capital-separate"]}],"include_touching":[{"group":"line-a","start":0,"end":16,"members":["a-tie-1","a-tie-2","a-bridge","a-late"]},{"group":"line-a","start":17,"end":19,"members":["a-gap"]},{"group":"line-b","start":-9223372036854775808,"end":9223372036854775807,"members":["b-extreme-earlier","b-extreme-later"]},{"group":"Line-a","start":7,"end":18,"members":["capital-separate"]}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong synthetic source-provenance windows: %v / %v", err, err2)
	}
}
