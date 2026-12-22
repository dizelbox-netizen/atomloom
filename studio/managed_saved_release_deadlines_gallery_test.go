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
	fixture "github.com/dizelbox-netizen/atomloom/examples/saved-release-deadlines"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedSavedReleaseDeadlines(t *testing.T) {
	const id = "saved-release-deadlines"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_release_deadlines") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Сверить сроки публикаций" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["audit"] != "records" || ports["missing"] != "records" {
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
	if !operations["records.audit_release_deadlines_int@1.0.0"] || !operations["records.where_equal@1.0.0"] {
		t.Fatal("Inspect must show both explicit operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"audit":[{"key":"early","observed":-9223372036854775808,"opens":0,"due":9223372036854775807,"first_available":-9223372036854775808,"offset_from_due":"-18446744073709551615","status":"early"},{"key":"ontime","observed":0,"opens":6,"due":8,"first_available":8,"offset_from_due":"0","status":"on_time"},{"key":"late","observed":0,"opens":3,"due":5,"first_available":6,"offset_from_due":"1","status":"late"},{"key":"pending","observed":0,"opens":6,"due":10,"first_available":null,"offset_from_due":null,"status":"pending"},{"key":"missing","observed":0,"opens":0,"due":9,"first_available":null,"offset_from_due":null,"status":"missing_as_of"},{"key":"ontime","observed":1,"opens":4,"due":7,"first_available":4,"offset_from_due":"-3","status":"on_time"}],"missing":[{"key":"missing","observed":0,"opens":0,"due":9,"first_available":null,"offset_from_due":null,"status":"missing_as_of"}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong release status, offset or explicitly filtered missing rows: %v / %v", err, err2)
	}
}
