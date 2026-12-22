package webdata

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// Race independent callers using one durable operation. Never replace the
// reviewed plan with a different one to get around an ambiguous response.
func TestActionSequenceRacingRecovery(t *testing.T) {
	var clicks, posts, requests atomic.Int32
	var lost atomic.Bool
	const marker = "only-for-this-test"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if clicks.Load() != 1 || r.Header.Get("Authorization") != "Bearer "+marker {
			t.Error("prerequisite or authorization missing")
			w.WriteHeader(403)
			return
		}
		switch r.Method + " " + r.RequestURI {
		case "GET /item/1":
			if posts.Load() == 0 {
				io.WriteString(w, "pending")
				return
			}
			if !lost.Swap(true) {
				w.WriteHeader(503)
				io.WriteString(w, marker)
				return
			}
			io.WriteString(w, "done")
		case "POST /item/1/status":
			body, _ := io.ReadAll(io.LimitReader(r.Body, 128))
			if string(body) != `{"state":"done"}` || posts.Add(1) != 1 {
				t.Error("unexpected submission")
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	pool := NewHTTPPool(roots)
	defer pool.Close()
	doc, err := os.ReadFile("../examples/action-sequence/sequence.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := bytes.ReplaceAll(doc, []byte("https://status.example.invalid"), []byte(srv.URL))
	r := std.Registry()
	p, err := PlanActionSequence(r, spec)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	driver := browserFake(func(c BrowserCommand) (bool, error) {
		calls.Add(1)
		switch c.Op {
		case "click":
			clicks.Add(1)
		case "matches":
			return clicks.Load() == 1, nil
		}
		return true, nil
	})
	o := ActionSequenceOptions{Scope: p.Scope, Operation: "item-1", Store: &al.Memory{},
		Access:    map[string]ActionStageAccess{"finish": {Revision: "first", Driver: driver}, "record": {Revision: "second", Bearer: marker, Pool: pool}},
		Authorize: func(_ context.Context, stage, step string) error { return nil },
	}
	ctx := t.Context()
	// Reject a revoked second grant even before opening the first page.
	denied := o
	denied.Authorize = func(_ context.Context, stage, step string) error {
		if stage == "record" {
			return errors.New(marker)
		}
		return nil
	}
	if _, err = RunActionSequence(ctx, r, spec, denied); !al.Is(err, al.Denied) || strings.Contains(err.Error(), marker) || calls.Load() != 0 {
		t.Fatal(err)
	}
	first, err := RunActionSequence(ctx, r, spec, o)
	if err == nil || first.Verified || first.StoppedAt != "record" || len(first.Stages) != 1 || first.InterruptedDelivery != "attempted" ||
		strings.Contains(err.Error(), marker) || posts.Load() != 1 || clicks.Load() != 1 {
		t.Fatal(err, first)
	}
	reqs, commands := requests.Load(), calls.Load()
	other := o.Access["record"]
	drift := other
	drift.Revision = "replacement"
	o.Access["record"] = drift
	if _, err := RunActionSequence(ctx, r, spec, o); !al.Is(err, al.Conflict) || reqs != requests.Load() || commands != calls.Load() {
		t.Fatal(err)
	}
	o.Access["record"] = other
	// Compare a changed, valid document with its own correct new digest.
	changed := bytes.ReplaceAll(spec, []byte("record-completion"), []byte("other"))
	alt, err := PlanActionSequence(r, changed)
	if err != nil || alt.Scope == p.Scope {
		t.Fatal(err)
	}
	different := o
	different.Scope = alt.Scope
	if _, err = RunActionSequence(ctx, r, changed, different); !al.Is(err, al.Conflict) || reqs != requests.Load() || commands != calls.Load() {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			result, err := RunActionSequence(ctx, r, spec, o)
			if err != nil || !result.Verified || len(result.Stages) != 2 || !result.Stages[0].Recheck || result.Stages[1].Delivery != "attempted" {
				t.Error(err, result)
			}
		})
	}
	wg.Wait()
	if posts.Load() != 1 || clicks.Load() != 1 || requests.Load() != reqs+12 {
		t.Fatal(clicks.Load(), posts.Load(), requests.Load())
	}
}
