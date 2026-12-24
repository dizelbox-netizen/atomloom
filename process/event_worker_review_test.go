package process

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestReviewEventWorkerRoutePure(t *testing.T) {
	var registry al.Registry
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "fixture.review_event", Version: "1.0.0", Inputs: al.Ports{"payload": al.Object}, Output: al.Object, Effect: al.Pure},
		{Name: "fixture.review_worker", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
	} {
		if e := registry.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Denied) }}); e != nil {
			t.Fatal(e)
		}
	}
	atoms := registry.Snapshot()
	doc := func(raw string) EventWorkerReviewDocument {
		t.Helper()
		p, e := (al.Compiler{Atoms: atoms}).CompileJSON([]byte(raw))
		if e != nil {
			t.Fatal(e)
		}
		return EventWorkerReviewDocument{[]byte(raw), eventWorkerSHA([]byte(raw)), p.Hash()}
	}
	ed := doc(`{"schema":1,"name":"event_shape","inputs":{"payload":"object"},"steps":[{"id":"make","use":"fixture.review_event@1.0.0","with":{"payload":{"ref":"inputs.payload"}}}],"outputs":{"result":{"ref":"steps.make"}}}`)
	wd := doc(`{"schema":1,"name":"worker_shape","inputs":{"n":"int64"},"steps":[{"id":"work","use":"fixture.review_worker@1.0.0","with":{"n":{"ref":"inputs.n"}}}],"outputs":{"result":{"ref":"steps.work"}}}`)
	// Independently construct the existing local-v1 route against a spy store.
	spy := &eventWorkerReviewStore{}
	expected, e := NewEventWorkerRoute(spy, nil, atoms, ed.Document, ed.PlanSHA256, workerqueue.Config{Nodes: []string{"local-a", "local-b"}, Lease: 20 * time.Second, RetryDelay: time.Second}, wd.Document, wd.PlanSHA256, 2)
	if e != nil || spy.calls != 0 || calls != 0 {
		t.Fatal(e, spy.calls, calls)
	}
	trigger := EventWorkerReviewTrigger{"urn:example:review", "example.input.v1", "2001-01-01T00:00:00.123456789+03:00", "2001-01-01T00:01:00+03:00"}
	got, e := ReviewEventWorkerRoute(t.Context(), atoms, ed, wd, 2, trigger)
	if e != nil || calls != 0 || got.Binding != expected.Binding() || got.Schema != 1 || got.QueueProfile != "local-v1" || got.Attempts != 2 || got.Trigger != trigger {
		t.Fatal(e, calls, got)
	}
	if !maps.Equal(got.Event.Inputs, al.Ports{"payload": al.Object}) || !maps.Equal(got.Event.Outputs, al.Ports{"result": al.Object}) || !maps.Equal(got.Worker.Inputs, al.Ports{"n": al.Int}) || !maps.Equal(got.Worker.Outputs, al.Ports{"result": al.Int}) {
		t.Fatal("typed ports mismatch")
	}
	var spec map[string]any
	if e = json.Unmarshal([]byte(got.RouteSpecJSON), &spec); e != nil || len(spec) != 7 || got.RouteSpecSHA256 != eventWorkerSHA([]byte(got.RouteSpecJSON)) || spec["event_sha256"] != ed.DocumentSHA256 || spec["worker_sha256"] != wd.DocumentSHA256 {
		t.Fatal(e, spec)
	}
	// Change a declaration without changing the route or raw spec binding.
	changed := trigger
	changed.Source = "urn:example:another"
	changed.NotBefore = "2000-01-01T00:00:00Z"
	alt, e := ReviewEventWorkerRoute(t.Context(), atoms, ed, wd, 2, changed)
	if e != nil || alt.Binding != got.Binding || alt.RouteSpecJSON != got.RouteSpecJSON || alt.Trigger != changed {
		t.Fatal(e, alt)
	}
	// Raw whitespace is pinned by the export but not the semantic binding.
	altered := ed
	altered.Document = append([]byte(" "), ed.Document...)
	altered.DocumentSHA256 = eventWorkerSHA(altered.Document)
	alt, e = ReviewEventWorkerRoute(t.Context(), atoms, altered, wd, 2, trigger)
	if e != nil || alt.Binding != got.Binding || alt.RouteSpecSHA256 == got.RouteSpecSHA256 {
		t.Fatal(e, alt)
	}
	wrong := wd
	wrong.DocumentSHA256 = strings.Repeat("0", 64)
	if _, e = ReviewEventWorkerRoute(t.Context(), atoms, ed, wrong, 2, trigger); al.CodeOf(e) != al.Conflict {
		t.Fatal(e)
	}
	wrong = wd
	wrong.PlanSHA256 = strings.Repeat("0", 64)
	if _, e = ReviewEventWorkerRoute(t.Context(), atoms, ed, wrong, 2, trigger); al.CodeOf(e) != al.Version {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = ReviewEventWorkerRoute(ctx, atoms, ed, wd, 2, trigger); al.CodeOf(e) != al.Canceled {
		t.Fatal(e)
	}
	if calls != 0 || spy.calls != 0 {
		t.Fatal("review invoked atom/store", calls, spy.calls)
	}
}
