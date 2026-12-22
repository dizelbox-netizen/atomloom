package process_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
)

type waitClock struct{ now time.Time }

func (c *waitClock) Now() time.Time                                   { return c.now }
func (c *waitClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }

func waitPlan(t *testing.T, name string) *al.Plan {
	t.Helper()
	f := al.New(name, al.Ports{"amount": al.Int})
	f.Outputs["value"] = f.Add("double", "integer.add@1.0.0", al.Args{"left": al.Ref("inputs.amount"), "right": al.Ref("inputs.amount")})
	p, err := al.Compile(std.Registry().Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func waitMessage(t *testing.T, id, source string, at time.Time, data al.Inputs) []byte {
	t.Helper()
	b, err := json.Marshal(al.Inputs{"specversion": "1.0", "id": id, "source": source, "type": "inventory.count", "time": at.UTC().Format(time.RFC3339Nano), "data": data})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEventWaitBoundaries(t *testing.T) {
	ctx := context.Background()
	c := &waitClock{time.Unix(100, 0)}
	h := process.Host{DB: &al.Memory{}, Clock: c}
	p := waitPlan(t, "bound")
	wrong := waitPlan(t, "different")
	due, until := c.now.Add(time.Second), c.now.Add(time.Minute)
	run, err := h.StartEventWait("preview", p, "urn:synthetic:inventory", "inventory.count", due, until, 3)
	if err != nil || run.Status != process.Waiting {
		t.Fatal(run, err)
	}
	msg := waitMessage(t, "fixture-1", "urn:synthetic:inventory", due, al.Inputs{"amount": int64(7)})
	arm := func(rev uint64, plan *al.Plan, b []byte, want al.Code) {
		t.Helper()
		_, ok, e := h.SignalEvent(run.ID, rev, plan, b)
		if ok || !al.Is(e, want) {
			t.Fatalf("want %s got %v", want, e)
		}
	}
	arm(run.Revision, p, msg, al.Conflict)
	c.now = due
	if _, e := h.Tick(ctx, run.ID, run.Revision, p, nil, al.Limits{}); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e := h.Control(run.ID, run.Revision, process.Queued); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	arm(run.Revision, p, waitMessage(t, "fixture-1", "urn:synthetic:wrong", due, al.Inputs{"amount": int64(7)}), al.Denied)
	arm(run.Revision, p, waitMessage(t, "fixture-1", "urn:synthetic:inventory", due, al.Inputs{"amount": "7"}), al.Invalid)
	arm(run.Revision, p, waitMessage(t, "fixture-1", "urn:synthetic:inventory", due.Add(-time.Nanosecond), al.Inputs{"amount": int64(7)}), al.Conflict)
	arm(run.Revision, p, waitMessage(t, "fixture-1", "urn:synthetic:inventory", due.Add(time.Second), al.Inputs{"amount": int64(7)}), al.Conflict)
	arm(run.Revision, p, []byte(strings.ReplaceAll(string(msg), "inventory.count", "inventory.other")), al.Denied)
	arm(run.Revision+1, p, msg, al.Conflict)
	arm(run.Revision, wrong, msg, al.Version)
	arm(run.Revision, p, make([]byte, 256<<10+1), al.Limit)
	got, err := h.Get(run.ID)
	if err != nil || got.Revision != run.Revision || got.Remaining != 3 || got.Event.ID != "" {
		t.Fatal(got, err)
	}
	c.now = until
	arm(run.Revision, p, msg, al.Conflict)
	expired, err := h.Tick(ctx, run.ID, run.Revision, p, nil, al.Limits{})
	if err != nil || expired.Status != process.Rejected || expired.Error != al.Limit || expired.Remaining != 3 {
		t.Fatal(expired, err)
	}
}

func TestEventWaitRejectsEffectfulPlan(t *testing.T) {
	r := std.Registry()
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: "test.write", Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"state.write"}},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("write handler reached"); return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	f := al.New("unsafe", al.Ports{"amount": al.Int})
	f.Outputs["value"] = f.Add("unsafe", "test.write@1.0.0", al.Args{"x": al.Ref("inputs.amount")})
	p, err := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	c := &waitClock{time.Unix(100, 0)}
	h := process.Host{DB: &al.Memory{}, Clock: c}
	if _, err := h.StartEventWait("empty", &al.Plan{}, "urn:synthetic:inventory", "inventory.count", c.now, c.now.Add(time.Minute), 2); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
	if _, err = h.StartEventWait("unsafe", p, "urn:synthetic:inventory", "inventory.count", c.now, c.now.Add(time.Minute), 2); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}
