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
	fixture "github.com/dizelbox-netizen/atomloom/examples/linear-rational-series"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedLinearRationalSeries(t *testing.T) {
	const id = "linear-rational-series"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_exact_linear_sampling") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Оценить значения между измерениями" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["points"] != "records" || ports["area"] != "object" {
		t.Fatal("Inspect must show two typed outputs without executing")
	}
	operations := make(map[string]bool)
	for _, raw := range steps {
		operation, ok := raw.(al.Inputs)["operation"].(string)
		if !ok {
			t.Fatal("missing compiled operation name")
		}
		operations[operation] = true
	}
	if !operations["metrics.linear_resample_rational_int@1.0.0"] || !operations["metrics.linear_integral_rational_int@1.0.0"] {
		t.Fatal("Inspect must show both explicit rational-series operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	got, err := al.Decode([]byte(run["outputs"].(string)))
	want, err2 := al.Decode([]byte(`{"points":[{"at":0,"status":"observed","value":{"numerator":"-2","denominator":"1"}},{"at":1,"status":"interpolated","value":{"numerator":"-1","denominator":"1"}},{"at":5,"status":"gap","value":null},{"at":4,"status":"observed","value":{"numerator":"7","denominator":"1"}},{"at":12,"status":"observed","value":{"numerator":"9","denominator":"1"}},{"at":-1,"status":"outside","value":null},{"at":1,"status":"interpolated","value":{"numerator":"-1","denominator":"1"}}],"area":{"start":0,"end":1,"status":"covered","integral":{"numerator":"-3","denominator":"2"}}}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong observed/interpolated/gap/outside points or negative exact area: %v / %v", err, err2)
	}
}
