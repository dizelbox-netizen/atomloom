//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	gpx "github.com/dizelbox-netizen/atomloom/examples/saved-gpx-segment-summary"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioGPXReviewedFileOverlay(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	source, sample := gpx.Fixture()
	p, b, err := wb.compilePreviewDocument(source)
	if err != nil || !b {
		t.Fatal(err)
	}
	run := func(path, origin string, m al.Inputs, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.preview(w, req, m)
		if w.Code != status || bytes.Contains(w.Body.Bytes(), []byte("private-gpx-marker")) {
			t.Fatalf("%d want %d: %.500s", w.Code, status, w.Body.String())
		}
		o, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return o.(al.Inputs)
	}
	fresh := func(inputs string) al.Inputs {
		return al.Inputs{"formula": source, "inputs": inputs, "execute": true, "gpx_sample_plan": p.Hash(), "gpx_sample_bundle": visualBundleIdentity(source)}
	}
	decode := func(s string) any {
		v, e := al.Decode([]byte(s))
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if result := run("/api/preview", "http://127.0.0.1:7071", fresh(sample), 200); !equalGPXJSON(t, result["outputs"].(string), gpx.Expected()) || result["step_values"] != nil {
		t.Fatal(result)
	}
	for _, tc := range []struct {
		field  string
		value  any
		status int
	}{
		{"gpx_sample_plan", strings.Repeat("0", 64), 422},
		{"gpx_sample_bundle", strings.Repeat("0", 64), 422},
		{"formula", source + "\n# changed", 422},
		{"execute", false, 400},
		{"trace", "top_level", 400},
	} {
		m := fresh("private-gpx-marker")
		m[tc.field] = tc.value
		if o := run("/api/preview", "", m, tc.status); o["outputs"] != nil {
			t.Fatal(o)
		}
	}
	run("/api/preview?", "", fresh(sample), 400)
	run("/api/preview-stream", "", fresh(sample), 400)
	run("/api/preview", "http://127.0.0.1:7072", fresh(sample), 403)
	makeInput := func(text string) string {
		b, e := json.Marshal(al.Inputs{"text": text})
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	body := decode(sample).(al.Inputs)["text"].(string)
	if data := run("/api/preview", "", fresh(makeInput("\ufeff"+strings.ReplaceAll(body, "\n", "\r\n"))), 200); !equalGPXJSON(t, data["outputs"].(string), gpx.Expected()) {
		t.Fatal(data)
	}
	run("/api/preview", "", fresh(makeInput(strings.Repeat("x", (256<<10)+1))), 413)
	run("/api/preview", "", fresh(makeInput("private-gpx-marker")), 422)
	run("/api/preview", "", fresh(`{"text":"private-gpx-marker","text":"test"}`), 422)
	root := `<gpx xmlns="http://www.topografix.com/GPX/1/1" version="1.1" creator="private-gpx-marker"><trk><trkseg>`
	for _, n := range []int{128, 129} {
		status := 200
		if n == 129 {
			status = 422
		}
		data := run("/api/preview", "", fresh(makeInput(root+strings.Repeat(`<trkpt lat="0" lon="0"/>`, n)+"</trkseg></trk></gpx>")), status)
		if n == 129 && data["outputs"] != nil {
			t.Fatal(data)
		}
	}
}

func equalGPXJSON(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y map[string]any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	xx, _ := json.Marshal(x)
	yy, _ := json.Marshal(y)
	return bytes.Equal(xx, yy)
}
