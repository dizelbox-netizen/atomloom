//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	example "github.com/dizelbox-netizen/atomloom/examples/saved-gpx-segment-summary"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioGPXGalleryManualSegmentPreview(t *testing.T) {
	const id = "saved-gpx-segment-summary"
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	metadataOnly := local{slots: make(chan struct{}, 1)}
	post := func(h local, path string, body al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s: %d want %d %s", path, w.Code, want, w.Body.String())
		}
		if bytes.Contains(w.Body.Bytes(), []byte("<trkpt")) {
			t.Fatal("raw XML in HTTP JSON")
		}
		v, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	page := httptest.NewRecorder()
	metadataOnly.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	if page.Code != 200 || strings.Contains(page.Body.String(), id) || strings.Contains(page.Body.String(), "AtomLoom Synthetic Segment Gallery") {
		t.Fatal("managed card leaked into legacy bootstrap")
	}
	discovery := post(metadataOnly, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": "длину сегментов GPX"}, 200)
	items, ok := discovery["items"].([]any)
	if !ok || len(items) != 1 || discovery["next_cursor"] != nil {
		t.Fatal("not one constrained discovery result", discovery)
	}
	listed := items[0].(al.Inputs)
	if listed["id"] != id || listed["format"] != "loom_bundle" || len(listed) != 5 {
		t.Fatal("discovery was not metadata-only", listed)
	}
	source, sample := example.Fixture()
	fixture := post(metadataOnly, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if fixture["formula"] != source || fixture["inputs"] != sample || fixture["id"] != id || len(fixture) != 4 {
		t.Fatal("not exact hydrated fixture")
	}
	plan, bundle, err := wb.compilePreviewDocument(source)
	if err != nil || !bundle || plan.RequirePure() != nil || len(plan.Capabilities()) != 0 {
		t.Fatal("not a local pure bundle", err)
	}
	graph, err := compiledGraph(plan, plan.Canonical())
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]string{"points": "gpx.decode_trackpoints_e6@1.0.0", "lagged": "records.group_lag@1.0.0", "segment_stats": "records.group_stats_int@1.0.0"}
	for _, node := range graph.Steps {
		if op, ok := nodes[node.ID]; ok {
			if node.Operation != op {
				t.Fatal("unexpected atom", node)
			}
			delete(nodes, node.ID)
		}
	}
	if len(nodes) != 0 || graph.OutputRefs["segments"] != "steps.summary" || !strings.Contains(source, "geo.great_circle_m_e6@1.0.0") {
		t.Fatal("missing inspectable decoder, predecessor, distance or output", nodes)
	}
	req := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	if preview := post(wb, "/api/preview", req, 200); preview["outputs"] != nil {
		t.Fatal("inspect ran formula")
	}
	dec := func(raw string) al.Inputs {
		t.Helper()
		v, e := al.Decode([]byte(raw))
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	text := dec(sample)["text"].(string)
	c := al.Compiler{Atoms: r.Snapshot()}
	out, err := c.Invoke(context.Background(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": text}, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	points := out.([]any)
	if len(points) != 5 || !reflect.DeepEqual(points[0], al.Inputs{"track": int64(1), "segment": int64(2), "index": int64(1), "lat_e6": int64(0), "lon_e6": int64(0), "at": "2025-01-02T00:00:00Z"}) ||
		points[1].(al.Inputs)["at"] != "2025-01-01T00:00:00Z" ||
		points[2].(al.Inputs)["segment"] != int64(3) || points[2].(al.Inputs)["at"] != nil ||
		points[4].(al.Inputs)["lon_e6"] != int64(-179999000) {
		t.Fatal("decoder did not preserve source coordinate/order/gap semantics", points)
	}
	req["execute"] = true
	result := post(wb, "/api/preview", req, 200)
	want := dec(example.Expected())
	if got := dec(result["outputs"].(string)); !reflect.DeepEqual(got, want) || result["step_values"] != nil ||
		strings.Contains(result["outputs"].(string), "time") || strings.Contains(result["outputs"].(string), "lon_e6") {
		t.Fatal("manual summary was not exact or exposed raw point fields", got)
	}
	edited, err := json.Marshal(al.Inputs{"text": strings.Replace(text, `lon="1"`, `lon="2"`, 1)})
	if err != nil {
		t.Fatal(err)
	}
	req["inputs"] = string(edited)
	updated := dec(post(wb, "/api/preview", req, 200)["outputs"].(string))
	if counts := updated["segments"].([]any); len(counts) != 3 || counts[0].(al.Inputs)["length_m"] != int64(222390) ||
		!reflect.DeepEqual(counts[1:], want["segments"].([]any)[1:]) {
		t.Fatal("editable fixture crossed a segment boundary", updated)
	}
	bad, err := json.Marshal(al.Inputs{"text": strings.Replace(text, "</gpx>", "<rte/></gpx>", 1)})
	if err != nil {
		t.Fatal(err)
	}
	req["inputs"] = string(bad)
	if post(wb, "/api/preview", req, 422)["outputs"] != nil {
		t.Fatal("unsupported route produced partial output")
	}
}
