//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	stereo "github.com/dizelbox-netizen/atomloom/examples/stereo-pcm16-balance"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioStereoPCM16BalanceManagedFixture(t *testing.T) {
	const id = "stereo-pcm16-balance"
	source, inputs := stereo.Fixture()
	post := func(wb local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != 200 || e != nil {
			t.Fatal(w.Code, e)
		}
		return v.(al.Inputs)
	}
	inert := local{slots: make(chan struct{}, 1)}
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items := listed["items"].([]any)
	if len(items) != 1 || items[0].(al.Inputs)["id"] != id || listed["next_cursor"] != nil {
		t.Fatal("not an exact discoverable card")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" || !strings.Contains(loaded["meta"].(al.Inputs)["help"].(string), "не децибелы") {
		t.Fatal("wrong source/sample or unit")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	if check := post(running, "/api/preview", req); check["outputs"] != nil {
		t.Fatal("Inspect executed")
	}
	for _, tc := range []struct {
		width       string
		rows        int
		first, last int64
	}{
		{"2", 3, 4294705157, 250000},
		{"3", 2, 4294705157, 250000},
		{"1", 5, 1, 250000},
	} {
		req["inputs"] = strings.Replace(inputs, `"window_frames": 2`, `"window_frames": `+tc.width, 1)
		req["execute"] = true
		p := post(running, "/api/preview", req)
		result, e := al.Decode([]byte(p["outputs"].(string)))
		if e != nil {
			t.Fatal(e)
		}
		object := result.(al.Inputs)
		w := object["windows"].([]any)
		if len(object) != 2 || len(w) != tc.rows || w[0].(al.Inputs)["sum_signal_squares"] != tc.first || w[len(w)-1].(al.Inputs)["sum_signal_squares"] != tc.last {
			t.Fatal("wrong exact windows", tc.width)
		}
	}
}
