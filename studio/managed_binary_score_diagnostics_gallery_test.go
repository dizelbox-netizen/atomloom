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
	fixture "github.com/dizelbox-netizen/atomloom/examples/binary-score-diagnostics"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedBinaryScoreDiagnostics(t *testing.T) {
	const id = "binary-score-diagnostics"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "review_saved_binary_scores") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Проверить пороги и AUC по сохранённым оценкам" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 2 || ports["curve"] != "records" || ports["ranking"] != "object" {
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
	if !operations["metrics.binary_score_curve_int@1.0.0"] || !operations["metrics.binary_score_auc_int@1.0.0"] {
		t.Fatal("Inspect must show both explicit score operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	got, err := al.Decode([]byte(run["outputs"].(string)))
	want, err2 := al.Decode([]byte(`{"curve":[{"threshold":9223372036854775807,"true_positive":1,"false_positive":0,"true_negative":2,"false_negative":1},{"threshold":0,"true_positive":2,"false_positive":1,"true_negative":1,"false_negative":0},{"threshold":-9223372036854775808,"true_positive":2,"false_positive":2,"true_negative":0,"false_negative":0}],"ranking":{"positives":2,"negatives":2,"concordant_pairs":3,"tied_pairs":1,"discordant_pairs":0,"auc":{"numerator":7,"denominator":8}}}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong synthetic binary score counts or exact AUC: %v / %v", err, err2)
	}
}
