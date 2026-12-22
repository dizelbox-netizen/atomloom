package atomloom

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestOptInParallelReadAndDeniedBranch(t *testing.T) {
	const readKey = "fixture.overlap@1.0.0"
	var r Registry
	var mu sync.Mutex
	started := 0
	ready := make(chan struct{})
	if e := r.Register(Func{
		Descriptor: Spec{Name: "fixture.overlap", Version: "1.0.0", Inputs: Ports{}, Output: Bool, Effect: Read, Capabilities: []string{"fixture.read"}},
		Apply: func(ctx context.Context, _ Inputs) (any, error) {
			mu.Lock()
			started++
			if started == 2 {
				close(ready)
			}
			mu.Unlock()
			select {
			case <-ready:
				return true, nil
			case <-ctx.Done():
				return nil, Reject(Canceled)
			}
		},
	}); e != nil {
		t.Fatal(e)
	}
	f := New("overlap", Ports{})
	f.Outputs["both"] = f.Block("parallel", readKey, Args{}, Control{Op: "parallel", Workers: 2, Cases: map[string]string{"peer": readKey}})
	p, e := (Compiler{Atoms: r.Snapshot(), Allow: map[Effect]bool{Read: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	g := &Guard{Identity: Identity{Subject: "test", Host: "test", Run: "test", Operation: "test"},
		ParallelReadAtoms: map[string]bool{readKey: true},
		Describe:          func(Spec, Inputs) (Terms, error) { return Terms{Resource: "fixture"}, nil },
		Policy:            func(context.Context, Request) Decision { return Allow },
	}
	out, e := p.Execute(context.Background(), Inputs{}, Limits{Guard: g, Workers: 2, Timeout: 2 * time.Second})
	if e != nil || out["both"].(Inputs)["peer"] != true || started != 2 {
		t.Fatal(out, started, e)
	}
	g.Policy = func(context.Context, Request) Decision { return Deny }
	if _, e = p.Execute(context.Background(), Inputs{}, Limits{Guard: g, Workers: 2}); !Is(e, Denied) || started != 2 {
		t.Fatal(started, e)
	}
}
