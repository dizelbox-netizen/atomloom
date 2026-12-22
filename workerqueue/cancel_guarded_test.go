package workerqueue

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCancelBeforeClaimExactAndExpiry(t *testing.T) {
	ctx := t.Context()
	atoms, clock := testSnapshot(t), new(testClock)
	db := new(al.Memory)
	q, err := New(db, atoms, clock, cfg)
	if err != nil {
		t.Fatal(err)
	}
	alt, err := New(new(al.Memory), atoms, clock, cfg)
	if err != nil {
		t.Fatal(err)
	}
	item := testSubmit(t, q, "fixed", 1, 3)
	other := testSubmit(t, alt, "fixed", 2, 3)
	if item.PlanHash != other.PlanHash || item.TaskHash == other.TaskHash {
		t.Fatal("broken fixture")
	}
	state := func() []byte {
		var raw []byte
		if err := db.View(func(s al.State) error { raw = bytes.Clone(s.Data[jobPrefix+"fixed"]); return nil }); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	refuse := func(ctx context.Context, plan, task string, attempt int, code al.Code) {
		t.Helper()
		before := state()
		got, err := q.CancelBeforeClaim(ctx, "fixed", plan, task, attempt)
		if !al.Is(err, code) || got != (Receipt{}) || !bytes.Equal(state(), before) {
			t.Fatal(got, err)
		}
	}
	refuse(ctx, item.PlanHash, other.TaskHash, 0, al.Conflict)
	refuse(ctx, strings.Repeat("0", 64), item.TaskHash, 0, al.Conflict)
	refuse(ctx, item.PlanHash, item.TaskHash, 1, al.Conflict)
	canceled, stop := context.WithCancel(ctx)
	stop()
	refuse(canceled, item.PlanHash, item.TaskHash, 0, al.Canceled)
	a := testClaim(t, q, "node-a", "fixed")
	refuse(ctx, item.PlanHash, item.TaskHash, 1, al.Conflict)
	clock.add(cfg.Lease)
	refuse(ctx, item.PlanHash, item.TaskHash, 1, al.Conflict)
	b := testClaim(t, q, "node-b", "fixed")
	if b.Attempt != a.Attempt+1 {
		t.Fatal(b.Attempt)
	}
	lastCompletion := completion(b, "", al.Unavailable)
	settledRetry, err := q.Finish(ctx, b.Node, b.Job, lastCompletion)
	if err != nil || settledRetry.Status != Retrying {
		t.Fatal(settledRetry, err)
	}
	refuse(ctx, item.PlanHash, item.TaskHash, b.Attempt-1, al.Conflict)
	due, err := q.Get("fixed")
	if err != nil {
		t.Fatal(err)
	}
	clock.add(due.Due.Sub(clock.Now()))
	got, err := q.CancelBeforeClaim(ctx, "fixed", item.PlanHash, item.TaskHash, b.Attempt)
	if err != nil || got != (Receipt{Job: "fixed", Attempt: b.Attempt, Status: Canceled, Error: al.Canceled}) {
		t.Fatal(got, err)
	}
	if err := db.View(func(s al.State) error {
		r, err := readJob(s, "fixed")
		if err != nil {
			return err
		}
		if r.Status != Canceled || len(r.Formula)+len(r.Inputs)+len(r.Result) != 0 ||
			r.Token != "" || r.Node != "" || !r.LeaseUntil.IsZero() || !r.Due.IsZero() ||
			r.TerminalAt.IsZero() || r.TaskHash != item.TaskHash {
			t.Fatal("incomplete terminal cleanup")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	refuse(ctx, item.PlanHash, item.TaskHash, b.Attempt, al.Conflict)
	beforeReplay := state()
	replayed, err := q.Finish(ctx, b.Node, b.Job, lastCompletion)
	if err != nil || replayed != settledRetry || !bytes.Equal(state(), beforeReplay) {
		t.Fatal(replayed, err)
	}
	if r, err := ReadResult(db, "fixed"); !al.Is(err, al.Unavailable) {
		t.Fatal(r, err)
	}
	clock.add(time.Second)
	if ids, err := q.PruneTerminal(ctx, clock.Now(), 1); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	if _, err = q.Submit(ctx, "fixed", testFormula("test.value@1.0.0"), al.Inputs{"number": int64(1)}, 3); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
}
