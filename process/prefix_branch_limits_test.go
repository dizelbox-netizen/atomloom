package process

import (
	"context"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPrefixCheckpointJoinExceedsDepth(t *testing.T) {
	var registry al.Registry
	spec := al.Spec{Name: "fixture.deep", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Object, Effect: al.Pure}
	err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, input al.Inputs) (any, error) {
		var v any = input["n"]
		for range 48 {
			v = al.Inputs{"next": v}
		}
		return v, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := al.New("depth", spec.Inputs)
	args := al.Args{"n": al.Ref("inputs.n")}
	f.Outputs["both"] = f.Block("a", spec.Key(), args, al.Control{Op: "parallel", Workers: 2, Cases: map[string]string{"right": spec.Key()}})
	f.Outputs["later"] = f.Add("z", spec.Key(), args)
	p, err := al.Compile(registry.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	cp := &al.Checkpoint{}
	saved := map[string]al.BranchCheckpoint{}
	journal := al.BranchJournal{RunID: "deep", Saved: saved, Save: func(_ context.Context, name string, b al.BranchCheckpoint) error {
		saved[name] = b
		return nil
	}}
	for range 2 {
		if _, err = p.AdvanceCheckpoint(t.Context(), branchInput(), al.Limits{Checkpoint: cp}, journal); !al.Is(err, al.Limit) {
			t.Fatalf("expected a bounded refusal, got %v", err)
		}
		if len(saved) != 2 || !reflect.DeepEqual(*cp, al.Checkpoint{}) {
			t.Fatalf("published an unreadable prefix: %+v, saved branches=%d", cp, len(saved))
		}
	}
}

func TestPrefixCheckpointInnerDeadlineLeavesPrefixUntouched(t *testing.T) {
	cp := &al.Checkpoint{}
	p := prefixTestPlan(t, "deadline", func(ctx context.Context, _ string) error {
		<-ctx.Done()
		return nil
	})
	journal := al.BranchJournal{RunID: "deadline", Save: func(context.Context, string, al.BranchCheckpoint) error {
		t.Error("unexpected parallel save")
		return nil
	}}
	ctx := t.Context()
	_, err := p.AdvanceCheckpoint(ctx, branchInput(), al.Limits{Checkpoint: cp, Timeout: 20 * time.Millisecond}, journal)
	if !al.Is(err, al.Canceled) || ctx.Err() != nil || !reflect.DeepEqual(*cp, al.Checkpoint{}) {
		t.Fatalf("internal deadline changed the prefix: %+v, %v", cp, err)
	}
}

func TestPrefixCheckpointNestedExecutionDoesNotShareBranchBudget(t *testing.T) {
	want, limits := branchReference(t)
	child := prefixTestPlan(t, "inside", nil)
	var fixture branchFixture
	fixture.beforeFast = func(ctx context.Context) error {
		var cp al.Checkpoint
		_, err := child.AdvanceCheckpoint(ctx, al.Inputs{"n": int64(1)}, al.Limits{Checkpoint: &cp}, al.BranchJournal{
			RunID: "independent", Save: func(context.Context, string, al.BranchCheckpoint) error { return al.Reject(al.Invalid) },
		})
		if err != nil || cp.Steps != 1 {
			t.Errorf("inner prefix %+v: %v", cp, err)
		}
		return err
	}
	h := PrefixHost{DB: new(al.Memory)}
	ctx := t.Context()
	p := fixture.plan(t)
	s, err := h.Start(ctx, "sample", p, branchInput(), limits)
	if err != nil {
		t.Fatal(err)
	}
	writes := 0
	interrupted := PrefixHost{DB: afterPrefixWrite{h.DB, func() error { writes++; return al.Reject(al.Unavailable) }}}
	if _, err = interrupted.Advance(ctx, "sample", s.Revision, p); !al.Is(err, al.Unavailable) {
		t.Fatal(err)
	}
	record, err := h.get("sample")
	if err != nil || record.Pending["main"].Steps != 7 {
		t.Fatal(err, record.Pending)
	}
	if err = interrupted.saveBranch(ctx, record, "main", record.Pending["main"]); err != nil || writes != 1 {
		t.Fatalf("duplicate persisted: writes=%d err=%v", writes, err)
	}
	if _, err = h.Advance(ctx, "sample", s.Revision, p); err != nil {
		t.Fatal(err)
	}
	got, err := h.Result("sample")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	assertBranchAccounting(t, h, limits)
}
