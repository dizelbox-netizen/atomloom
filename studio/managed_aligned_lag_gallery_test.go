//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/aligned-lag-comparison"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedAlignedLag(t *testing.T) {
	const id = "aligned-lag-comparison"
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
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong exact lazy-loaded fixture")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
	graph := inspect["graph"].(al.Inputs)
	if inspect["outputs"] != nil || graph["outputs"].(al.Inputs)["comparison"] != "records" ||
		graph["steps"].([]any)[0].(al.Inputs)["operation"] != "metrics.compare_aligned_lags_int@1.0.0" {
		t.Fatal("Inspect must show the reviewed atom and types without outputs")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	got, err := al.Decode([]byte(run["outputs"].(string)))
	want, err2 := al.Decode([]byte(`{"comparison":[{"lag":2,"paired":3,"left_unpaired":1,"right_unpaired":2,"absolute_error_sum":"1"},{"lag":0,"paired":1,"left_unpaired":3,"right_unpaired":4,"absolute_error_sum":"1"},{"lag":-2,"paired":2,"left_unpaired":2,"right_unpaired":3,"absolute_error_sum":"8"},{"lag":99,"paired":0,"left_unpaired":4,"right_unpaired":5,"absolute_error_sum":null}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong synthetic lag comparison: %v / %v", err, err2)
	}
}
