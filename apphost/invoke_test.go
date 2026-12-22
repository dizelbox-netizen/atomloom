package apphost

import (
	"context"
	"math"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestApplicationInvokeRoute(t *testing.T) {
	var r al.Registry
	var called atomic.Int32
	desc := al.Spec{Name: "fixture.count", Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure}
	handler := func(ctx context.Context, in al.Inputs) (any, error) { called.Add(1); return in["x"], nil }
	if err := r.Register(al.Func{Descriptor: desc, Apply: handler}); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"schema":1,"name":"embed","operations":{"demo.read@1.0.0":{"schema":1,"name":"route","inputs":{"x":"int64"},"steps":[{"id":"run","use":"fixture.count@1.0.0","with":{"x":{"ref":"inputs.x"}}}],"outputs":{"result":{"ref":"steps.run"},"hidden":{"ref":"inputs.x"}}}},"routes":[{"method":"POST","path":"/number","use":"demo.read@1.0.0","format":"json","output":"result"}]}`)
	app, err := Compile(raw, r.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	pin := app.Contract().Routes[0].PlanHash
	ctx := context.Background()
	input := al.Inputs{"x": int64(math.MaxInt64)}
	for _, tc := range []struct {
		m, p, h string
		in      al.Inputs
		code    al.Code
	}{
		{"POST", "/number", "", input, al.Conflict}, {"POST", "/number", strings.Repeat("0", 64), input, al.Conflict},
		{"GET", "/number", pin, input, al.Denied}, {"POST", "/%6eumber", pin, input, al.Denied},
		{"POST", "/number", pin, al.Inputs{"x": "1"}, al.Invalid}, {"POST", "/number", pin, al.Inputs{"x": int64(1), "y": true}, al.Invalid},
	} {
		out, e := app.InvokeRoute(ctx, tc.m, tc.p, tc.h, tc.in)
		if out != nil || !al.Is(e, tc.code) || called.Load() != 0 {
			t.Fatal(out, e, called.Load())
		}
	}
	dead, cancel := context.WithCancel(ctx)
	cancel()
	if out, e := app.InvokeRoute(dead, "POST", "/number", pin, input); out != nil || !al.Is(e, al.Canceled) || called.Load() != 0 {
		t.Fatal(out, e)
	}
	out, err := app.InvokeRoute(ctx, "POST", "/number", pin, input)
	if err != nil || len(out) != 1 || out["result"] != int64(math.MaxInt64) || called.Load() != 1 {
		t.Fatal(out, err)
	}
	req := httptest.NewRequest("POST", "/number", strings.NewReader(`{"x":9223372036854775807}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "9223372036854775807" || called.Load() != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	if out, e := compileTest(t).InvokeRoute(ctx, "POST", "/echo", pin, al.Inputs{"message": "x"}); out != nil || !al.Is(e, al.Denied) {
		t.Fatal(out, e)
	}
	var effects al.Registry
	desc.Effect = al.Read
	desc.Capabilities = []string{"fixture.read"}
	if e := effects.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	if _, e := Compile(raw, effects.Snapshot()); !al.Is(e, al.Denied) || called.Load() != 2 {
		t.Fatal(e, called.Load())
	}
}
