package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	localreplay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	reconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioKirovLocalGeneratedWorkspace(t *testing.T) {
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	call := func(body al.Inputs, origin string, code int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got %d want %d: %.160s", w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	body := al.Inputs{"action": "kirov_replay_workspace"}
	call(body, "http://localhost:7071", 403)
	call(al.Inputs{"action": "kirov_replay_workspace", "formula": "caller input"}, "", 400)
	var reply struct{ Formula, Inputs, Hash string }
	if err := json.Unmarshal([]byte(call(body, "http://127.0.0.1:7071", 200)), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply.Formula) > localreplay.MaxSource || len(reply.Inputs) > localreplay.MaxInputs {
		t.Fatal("workspace cap")
	}
	page := httptest.NewRecorder()
	wb.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	if strings.Contains(page.Body.String(), "formula kirov_local_replay") {
		t.Fatal("full bundle bundled into initial page")
	}
	compiled, bundled, err := wb.compilePreviewDocument(reply.Formula)
	if err != nil || !bundled || compiled.Hash() != reply.Hash || compiled.RequirePure() != nil || len(compiled.Capabilities()) != 0 {
		t.Fatal("wrong plan", err)
	}
	wantInputs := al.Ports{"m2_url": al.String, "m2_html": al.String, "mir_url": al.String, "mir_html": al.String, "polygon": al.Array, "previous": al.Records}
	wantOutputs := al.Ports{"new": al.Records, "price_changes": al.Records, "unobserved": al.Records, "next_snapshot": al.Records}
	if !maps.Equal(wantInputs, compiled.Inputs()) || !maps.Equal(wantOutputs, compiled.Outputs()) {
		t.Fatal("wrong contract")
	}
	read := func(raw string) al.Inputs {
		t.Helper()
		v, err := al.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	collect := func(out map[string]string, raw, entry string) {
		t.Helper()
		b, err := textdsl.ParseBundle([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range b.Declarations {
			key := decl.Key
			if key == "" {
				key = entry
			}
			if key != "" {
				out[key] = raw[decl.Start:decl.End]
			}
		}
	}
	up, upInputs := replay.Fixture()
	down, downInputs := reconcile.Fixture()
	servedInputs, authoredUp, authoredDown := read(reply.Inputs), read(upInputs), read(downInputs)
	for _, lane := range []struct {
		keys []string
		want al.Inputs
	}{
		{[]string{"m2_url", "m2_html", "mir_url", "mir_html"}, authoredUp},
		{[]string{"polygon", "previous"}, authoredDown},
	} {
		for _, key := range lane.keys {
			if !reflect.DeepEqual(servedInputs[key], lane.want[key]) {
				t.Fatal("the HTTP Workspace did not use the generated fixture", key)
			}
		}
	}
	orig := map[string]string{}
	collect(orig, up, "local.kirov_parse_pair@1.0.0")
	collect(orig, down, "local.kirov_reconcile_pair@1.0.0")
	combined := map[string]string{}
	collect(combined, reply.Formula, "")
	if len(orig) != 6 || !maps.Equal(orig, combined) {
		t.Fatal("a reused authored body changed")
	}
	pUp, _, err := wb.compilePreviewDocument(up)
	if err != nil {
		t.Fatal(err)
	}
	pDown, _, err := wb.compilePreviewDocument(down)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	observations, err := pUp.Execute(ctx, read(upInputs), al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	downstream := read(downInputs)
	downstream["observations"] = observations["observations"]
	want, err := pDown.Execute(ctx, downstream, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("../examples/kirov-observation-reconcile/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	// The combined entry changes additively: the reused source definitions
	// and three reconciliation results remain exactly equal to the old path.
	originalOutputs := func(combined al.Inputs) al.Inputs {
		return al.Inputs{"new": combined["new"], "price_changes": combined["price_changes"], "unobserved": combined["unobserved"]}
	}
	got, err := compiled.Execute(ctx, read(reply.Inputs), al.Limits{})
	if err != nil || !reflect.DeepEqual(originalOutputs(got), want) || !reflect.DeepEqual(originalOutputs(got), read(string(golden))) {
		t.Fatal("combined run differs", err)
	}
	baseline := read(reply.Inputs)
	before := baseline["previous"].([]any)
	envelopes := observations["observations"].(al.Inputs)
	m2 := envelopes["m2bomber"].(al.Inputs)["record"]
	mir := envelopes["mirkvartir"].(al.Inputs)["record"]
	firstExpected, ok := got["next_snapshot"].([]any)
	if !ok || !reflect.DeepEqual(firstExpected, []any{before[1], before[2], m2, mir}) {
		t.Fatal("baseline carry retained the wrong rows or order")
	}
	// Outside prior row stays untouched, including its exact int64 price.
	outside := maps.Clone(before[2].(al.Inputs))
	outside["price_rub"] = int64(9223372036854775807)
	before[2] = outside
	first, err := compiled.Execute(ctx, baseline, al.Limits{})
	if err != nil || !reflect.DeepEqual(originalOutputs(first), want) {
		t.Fatal("outside prior interfered with original outputs", err)
	}
	snapshot, ok := first["next_snapshot"].([]any)
	if !ok || !reflect.DeepEqual(snapshot, []any{before[1], outside, m2, mir}) {
		t.Fatal("first next_snapshot lost an untouched prior or positive card")
	}
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil || !bytes.Contains(snapshotJSON, []byte(`"price_rub":9223372036854775807`)) {
		t.Fatal("next_snapshot lost exact outside price", err)
	}
	reused, err := al.Decode(snapshotJSON)
	if err != nil {
		t.Fatal(err)
	}
	second := read(reply.Inputs)
	second["previous"] = reused
	second["mir_html"] = strings.Replace(second["mir_html"].(string), "schema.org/InStock", "schema.org/OutOfStock", 1)
	got, err = compiled.Execute(ctx, second, al.Limits{})
	if err != nil || !reflect.DeepEqual(got["new"], []any{}) || !reflect.DeepEqual(got["price_changes"], []any{}) ||
		!reflect.DeepEqual(got["unobserved"], []any{before[1], mir}) ||
		!reflect.DeepEqual(got["next_snapshot"], []any{before[1], outside, mir, m2}) {
		t.Fatal("nullable replay changed snapshot, outside scope or price semantics", err)
	}
	wrongURL := read(reply.Inputs)
	wrongURL["mir_url"] = "https://dom.mirkvartir.ru/" + strings.Repeat("0", 19) + "9/"
	wrongPolygon := read(reply.Inputs)
	wrongPolygon["polygon"] = wrongPolygon["polygon"].([]any)[:2]
	for _, bad := range []al.Inputs{wrongURL, wrongPolygon} {
		if out, err := compiled.Execute(ctx, bad, al.Limits{}); err == nil || out != nil {
			t.Fatal("invalid run returned data", err, out)
		}
	}
}
