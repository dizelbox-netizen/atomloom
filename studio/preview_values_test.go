package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioStepValuesExplicitFlatOnly(t *testing.T) {
	n := 0
	r := new(al.Registry)
	for _, entry := range []struct {
		name   string
		effect al.Effect
	}{{"fixture.echo", al.Pure}, {"fixture.effect", al.Write}} {
		var caps []string
		if entry.effect != al.Pure {
			caps = []string{"fixture.write"}
		}
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: entry.name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: entry.effect, Capabilities: caps}, Apply: func(_ context.Context, in al.Inputs) (any, error) { n++; return in["x"], nil }}); err != nil {
			t.Fatal(err)
		}
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 2)}
	f := `loom 1;
formula echo;
input x: int64;
let step = fixture.echo@1.0.0(x = $inputs.x);
output result = $steps.step;`
	post := func(path, source, origin string, execute bool, values any, status int) string {
		t.Helper()
		in := al.Inputs{"formula": source, "inputs": `{"x":9223372036854775807}`, "execute": execute}
		if values != nil {
			in["step_values"] = values
		}
		raw, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("got %d vs %d: %s", w.Code, status, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("not private/no-store")
		}
		return w.Body.String()
	}
	for _, invalid := range []struct {
		path, origin string
		exec         bool
		v            any
		code         int
	}{
		{"/api/preview", "", false, true, 400}, {"/api/preview", "", true, "true", 400},
		{"/api/preview-stream", "", true, true, 400}, {"/api/preview", "http://unrelated.invalid", true, true, 403},
	} {
		post(invalid.path, f, invalid.origin, invalid.exec, invalid.v, invalid.code)
	}
	post("/api/preview", strings.Replace(f, "fixture.echo", "fixture.effect", 1), "", true, true, 422)
	if n != 0 {
		t.Fatal("dispatched on invalid request")
	}
	if raw := post("/api/preview", f, "", true, nil, 200); strings.Contains(raw, "step_values") {
		t.Fatal(raw)
	}
	raw := post("/api/preview", f, "http://127.0.0.1", true, true, 200)
	if !strings.Contains(raw, `"step_values":[{"id":"step","status":"shown","json":"9223372036854775807"}]`) || n != 2 {
		t.Fatal(raw, n)
	}
}
