package studio

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioKirovReplayStage(t *testing.T) {
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	source, _, err := replay.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	const host = "http://127.0.0.1:7071"
	const m2 = "https://ru.m2bomber.com/obj/999000777/view/house-sell/sample-town/example-house"
	const mir = "https://dom.mirkvartir.ru/999000777/"
	// Not parseable as cards on purpose. Success demonstrates the pure
	// replay handlers were not accidentally triggered during staging.
	const m2Text = "m2 synthetic raw attachment \r\n &#35; <not-a-card> never-echo"
	const mirText = "<not-a-card> mir synthetic raw attachment"
	const polygon = `[{"lon_e6":-50000001,"lat_e6":5},{"lon_e6":-50000000,"lat_e6":5},{"lon_e6":-50000001,"lat_e6":6}]`
	const previous = `[{"id":"m2bomber:999000777","source":"m2bomber","price_rub":9223372036854775807,"lat_e6":5,"lon_e6":-50000001}]`
	valid := al.Inputs{"action": "kirov_replay_stage", "formula": source, "expected_plan": plan.Hash(),
		"m2_url": m2, "m2_html": m2Text, "mir_url": mir, "mir_html": mirText, "previous_json": previous, "polygon_json": polygon}
	call := func(tc al.Inputs, origin string, status int) string {
		t.Helper()
		raw, err := json.Marshal(tc)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, host+"/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected HTTP status %d (want %d), cache %q", w.Code, status, w.Header().Get("Cache-Control"))
		}
		if status != 200 && strings.Contains(w.Body.String(), "never-echo") {
			t.Fatal("failure leaked input")
		}
		return w.Body.String()
	}
	decode := func(raw string) al.Inputs {
		t.Helper()
		v, err := al.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	reply := decode(call(valid, host, 200))
	if len(reply) != 2 || reply["hash"] != plan.Hash() {
		t.Fatal("unexpected closed reply")
	}
	result := decode(reply["inputs"].(string))
	if len(result) != 6 || result["m2_url"] != m2 || result["mir_url"] != mir || result["m2_html"] != m2Text || result["mir_html"] != mirText ||
		result["previous"].([]any)[0].(al.Inputs)["price_rub"] != int64(9223372036854775807) ||
		result["polygon"].([]any)[0].(al.Inputs)["lon_e6"] != int64(-50000001) {
		t.Fatal("staging did not preserve exact detached inputs")
	}
	explicitEmpty := maps.Clone(valid)
	explicitEmpty["previous_json"] = "[]"
	if result := decode(decode(call(explicitEmpty, host, 200))["inputs"].(string)); len(result["previous"].([]any)) != 0 {
		t.Fatal("explicit empty prior replaced")
	}
	call(valid, "http://localhost:7071", 403)
	missing := maps.Clone(valid)
	delete(missing, "previous_json")
	call(missing, host, 400)
	for _, tc := range []struct {
		key   string
		value any
		want  int
	}{
		{"coverage", "complete", 400},
		{"previous_json", []any{}, 400},
		{"formula", source + "\n# edited", 403},
		{"expected_plan", strings.Repeat("0", 64), 409},
		{"expected_plan", "not a pin", 400},
		{"m2_url", mir, 422},
		{"mir_url", "https://different.invalid/000000000/", 422},
		{"m2_html", " \r\n", 422},
		{"mir_html", strings.Repeat("x", maxSampleTextFile+1), 413},
		{"previous_json", "", 422},
		{"previous_json", "null", 422},
		{"previous_json", `[{"price_rub":9223372036854775808}]`, 422},
		{"previous_json", `[{"id":1,"id":2}]`, 422},
		{"polygon_json", `[1,2,3]`, 422},
		{"polygon_json", `{"lat_e6":0,"lon_e6":0}`, 422},
	} {
		bad := maps.Clone(valid)
		bad[tc.key] = tc.value
		call(bad, host, tc.want)
	}
	big := maps.Clone(valid)
	big["m2_html"] = strings.Repeat("a", maxSampleTextFile)
	big["mir_html"] = strings.Repeat("b", maxSampleTextFile)
	call(big, host, 413)
}
