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
	fixture "github.com/dizelbox-netizen/atomloom/examples/observation-revision-history"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedObservationRevisionHistory(t *testing.T) {
	const id = "observation-revision-history"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_observation_revisions") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Посмотреть историю пересмотров измерений" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["known"] != "records" || ports["revised"] != "records" {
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
	if !operations["records.observation_revision_history_int@1.0.0"] || !operations["records.where_equal@1.0.0"] {
		t.Fatal("Inspect must show both explicit operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"known":[{"key":"A","observed":-9223372036854775808,"available":5,"value":-9223372036854775808,"prior_available":null,"prior_value":null,"delta":null,"status":"initial"},{"key":"A","observed":-9223372036854775808,"available":8,"value":-9223372036854775808,"prior_available":5,"prior_value":-9223372036854775808,"delta":"0","status":"repeated"},{"key":"A","observed":-9223372036854775808,"available":10,"value":9223372036854775807,"prior_available":8,"prior_value":-9223372036854775808,"delta":"18446744073709551615","status":"revised"},{"key":"A","observed":0,"available":10,"value":8,"prior_available":null,"prior_value":null,"delta":null,"status":"initial"},{"key":"B","observed":0,"available":3,"value":0,"prior_available":null,"prior_value":null,"delta":null,"status":"initial"}],"revised":[{"key":"A","observed":-9223372036854775808,"available":10,"value":9223372036854775807,"prior_available":8,"prior_value":-9223372036854775808,"delta":"18446744073709551615","status":"revised"}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong exact known releases or explicitly filtered revisions: %v / %v", err, err2)
	}
}
