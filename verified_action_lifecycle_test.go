package atomloom_test

import (
	"context"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type fixtureMarkProvider struct {
	confirms bool
	applies  atomic.Int32
	lookups  atomic.Int32
}

func (p *fixtureMarkProvider) Apply(context.Context, string, al.Inputs) (al.Receipt, error) {
	p.applies.Add(1)
	return al.Receipt{Value: true, Confirmed: p.confirms}, nil
}

func (p *fixtureMarkProvider) Lookup(context.Context, string) (al.Receipt, error) {
	p.lookups.Add(1)
	return al.Receipt{Value: true, Confirmed: false}, nil
}

func TestVerifiedActionLifecycle(t *testing.T) {
	const mark = "fixture.mark_reviewed@1.0.0"
	const read = "fixture.read_authoritative_count@1.0.0"
	const report = "fixture.require_verified_count@1.0.0"
	const expected = int64(math.MaxInt64)
	for _, scenario := range []struct {
		name      string
		confirmed bool
	}{{"confirmed_ack_only", true}, {"unresolved_receipt", false}} {
		t.Run(scenario.name, func(t *testing.T) {
			var observed atomic.Int64
			var reads, reports atomic.Int32
			stub := &fixtureMarkProvider{confirms: scenario.confirmed}
			var reg al.Registry
			register := func(name string, effect al.Effect, in al.Ports, out al.Kind, fn func(context.Context, al.Inputs) (any, error)) {
				t.Helper()
				spec := al.Spec{Name: name, Version: "1.0.0", Effect: effect, Inputs: in, Output: out}
				if effect != al.Pure {
					spec.Capabilities = []string{"fixture"}
				}
				if err := reg.Register(al.Func{Descriptor: spec, Apply: fn}); err != nil {
					t.Fatal(err)
				}
			}
			items := al.Ports{"item": al.String}
			register("fixture.mark_reviewed", al.Write, items, al.Bool,
				func(context.Context, al.Inputs) (any, error) { panic("write bypassed guard") })
			register("fixture.read_authoritative_count", al.Read,
				al.Ports{"item": al.String, "acknowledged": al.Bool}, al.Int,
				func(_ context.Context, in al.Inputs) (any, error) {
					reads.Add(1)
					if in["item"] != "fixture-only" || in["acknowledged"] != true {
						return nil, al.Reject(al.Invalid)
					}
					return observed.Load(), nil
				})
			register("fixture.require_verified_count", al.Pure, al.Ports{"count": al.Int}, al.Int,
				func(_ context.Context, in al.Inputs) (any, error) {
					if in["count"] != expected {
						return nil, al.Reject(al.Temporary)
					}
					reports.Add(1)
					return in["count"], nil
				})
			f := al.New("fixture_review_lifecycle", items)
			ack := f.Add("mark", mark, al.Args{"item": al.Ref("inputs.item")})
			count := f.Add("read", read, al.Args{"item": al.Ref("inputs.item"), "acknowledged": ack})
			f.Outputs["verified_count"] = f.Add("report", report, al.Args{"count": count})
			p, err := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Write: true, al.Read: true}}).Compile(f)
			if err != nil {
				t.Fatal(err)
			}

			var revoked bool
			var requestID string
			var requests int
			g := &al.Guard{
				Identity:  al.Identity{Host: "test", Subject: "fixture-owner", Run: "one", Operation: "fixture-review"},
				Store:     &al.Memory{},
				Providers: map[string]al.Provider{mark: stub},
				Describe: func(al.Spec, al.Inputs) (al.Terms, error) {
					return al.Terms{Resource: "fixture-only"}, nil
				},
				Policy: func(_ context.Context, q al.Request) al.Decision {
					switch q.Atom {
					case mark:
						if !revoked {
							return al.Ask
						}
					case read:
						return al.Allow
					}
					return al.Deny
				},
				Notify: func(event al.Event) {
					if event.State == "waiting" {
						requests++
						requestID = event.RequestID
					}
				},
			}
			clk := &clock{now: time.Unix(100, 0)}
			run := func() (al.Inputs, error) {
				return p.Execute(t.Context(), al.Inputs{"item": "fixture-only"}, al.Limits{Guard: g, Clock: clk})
			}
			fails := func(code al.Code) {
				t.Helper()
				if out, err := run(); len(out) != 0 || !al.Is(err, code) {
					t.Fatalf("want %s without output, got %v, %v", code, out, err)
				}
			}
			counters := func(a, l, r, p int32) {
				t.Helper()
				got := [4]int32{stub.applies.Load(), stub.lookups.Load(), reads.Load(), reports.Load()}
				if want := [4]int32{a, l, r, p}; got != want {
					t.Fatalf("apply/lookup/read/verified report = %v, want %v", got, want)
				}
			}
			fails(al.Pending)
			counters(0, 0, 0, 0)
			if requests != 1 || requestID == "" {
				t.Fatal("expected one explicit synthetic owner approval request")
			}
			if err := al.Approve(g.Store, requestID, clk.now.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			if !scenario.confirmed {
				fails(al.Unknown)
				counters(1, 0, 0, 0)
				fails(al.Unknown)
				counters(1, 1, 0, 0)
				return
			}

			fails(al.Temporary)
			counters(1, 0, 1, 0)
			observed.Store(expected)
			revoked = true
			fails(al.Denied)
			counters(1, 0, 1, 0)
			revoked = false
			// The guard checks current policy before reusing the exact
			// confirmed receipt; the authorized read is performed again.
			out, err := run()
			if err != nil || !reflect.DeepEqual(out, al.Inputs{"verified_count": expected}) {
				t.Fatalf("verified report mismatch: %v, %v", out, err)
			}
			counters(1, 0, 2, 1)
			if requests != 1 {
				t.Fatal("confirmed receipt reuse requested another grant")
			}
		})
	}
}
