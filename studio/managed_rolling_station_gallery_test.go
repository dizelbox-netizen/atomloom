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
	rolling "github.com/dizelbox-netizen/atomloom/examples/rolling-station-totals"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioRollingStationTotalsManagedFixture(t *testing.T) {
	const id = "rolling-station-totals"
	source, inputs := rolling.Fixture()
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

	const plan = "f5fd34e2236004f5fe0b6223307012bc936107ad4b6528627de5d7822101335c"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Посчитать скользящую сумму по станциям",
		"kind": "Контроль данных · текст .loom", "description": "Считает сумму последних наблюдений каждой станции в заданном порядке строк.",
		"format": "loom"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("discovery should return just one metadata item")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" {
		t.Fatal("wrong closed hydration receipt")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	if check := post(running, "/api/preview", req); check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}
	sample, err := al.Decode([]byte(inputs))
	if err != nil {
		t.Fatal(err)
	}
	rows := sample.(al.Inputs)["rows"].([]any)
	for _, tc := range []struct {
		width  string
		totals []any
	}{
		{"3", []any{nil, nil, nil, nil, int64(9223372036854775807), int64(-9223372036854775808), int64(0), int64(0), int64(-3)}},
		{"1", []any{int64(9223372036854775807), int64(-9223372036854775808), int64(1), int64(-1), int64(-1), int64(1), int64(0), int64(0), int64(-2)}},
	} {
		req["execute"] = true
		req["inputs"] = strings.Replace(inputs, `"observations":3`, `"observations":`+tc.width, 1)
		result := post(running, "/api/preview", req)
		wire, ok := result["outputs"].(string)
		if result["hash"] != plan || !ok {
			t.Fatal("Preview did not return reviewed plan outputs")
		}
		values, e := al.Decode([]byte(wire))
		if e != nil {
			t.Fatal(e)
		}
		expected := make([]any, len(rows))
		for i, raw := range rows {
			original := raw.(al.Inputs)
			expected[i] = al.Inputs{"ref": original["ref"], "delta": original["delta"], "station": original["station"],
				"recent_delta": tc.totals[i]}
		}
		if !reflect.DeepEqual(values, al.Inputs{"observations": expected}) {
			t.Fatal("unexpected exact Preview rows", tc.width)
		}
	}
}
