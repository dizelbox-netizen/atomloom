package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestWorkerServiceCommittedStatus(t *testing.T) {
	db := new(al.Memory)
	clock := &serviceClock{time.Unix(100, 0)}
	_, c, f, spec, doc, wp, cfg := queuedFixture(t, db, func(ctx context.Context, in al.Inputs) (any, error) {
		if in["tick"] == int64(2) {
			return nil, al.Reject(al.Temporary)
		}
		return al.Inputs{"count": int64(math.MaxInt64), "slot": in["scheduled_at"]}, nil
	}, 2)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	inspect := func(target int64) (WorkerServiceStatusReport, error) {
		t.Helper()
		var out WorkerServiceStatusReport
		e := db.View(func(st al.State) error {
			var e error
			out, e = InspectWorkerService(t.Context(), st, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", target)
			return e
		})
		return out, e
	}
	if r, e := inspect(3); !al.Is(e, al.Conflict) || r.Schema != 0 {
		t.Fatal(r, e)
	}
	w, e := OpenWorkerService(t.Context(), db, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", 3, clock)
	if e != nil {
		t.Fatal(e)
	}
	read := func() WorkerServiceStatusReport {
		t.Helper()
		before := stateBytes(t, db)
		r, e := inspect(3)
		if e != nil || !bytes.Equal(before, stateBytes(t, db)) {
			t.Fatal(r, e)
		}
		return r
	}
	r := read()
	if r.Schema != 1 || r.Observation != "committed_store_snapshot" || r.StoreRevision != "1" || r.LastSlot != nil || r.NextDue != nil || r.Jobs == nil || len(r.Jobs) != 0 || r.TargetSettled {
		t.Fatal(r)
	}
	worker := func(ctx context.Context, x process.Work) (process.WorkResult, error) {
		return process.WorkResult{Binding: x.Binding, PlanHash: x.PlanHash, Outputs: x.Inputs}, nil
	}
	advance := func(fn process.WorkerExecutor) {
		t.Helper()
		if _, _, e := w.Advance(t.Context(), fn); e != nil {
			t.Fatal(e)
		}
	}
	advance(worker)
	r = read()
	if r.Ticks != 1 || r.WorkerPending != 1 || r.Jobs[0].Status != workerqueue.Queued || r.Jobs[0].Attempt != 0 || r.Jobs[0].Deadline != nil || r.Jobs[0].ResultReceipt != nil {
		t.Fatal(r)
	}
	// Observe the real committed claim from inside the injected trusted child.
	advance(func(ctx context.Context, x process.Work) (process.WorkResult, error) {
		a := read()
		if a.Jobs[0].Status != workerqueue.Running || a.Jobs[0].Attempt != 1 || a.Jobs[0].DeadlineKind != "lease_until" || a.Jobs[0].Deadline == nil ||
			!a.Jobs[0].Deadline.Equal(time.Unix(101, 0)) || a.Jobs[0].ResultReceipt != nil {
			t.Fatal(a)
		}
		return process.WorkResult{}, al.Reject(al.Temporary)
	})
	r = read()
	if r.Jobs[0].Status != workerqueue.Retrying || r.Jobs[0].DeadlineKind != "retry_due" || r.Jobs[0].Code == nil || *r.Jobs[0].Code != al.Temporary {
		t.Fatal(r)
	}
	clock.now = clock.now.Add(time.Second)
	advance(worker)
	r = read()
	expected := []byte(`{"count":9223372036854775807,"slot":100}`)
	sum := sha256.Sum256(expected)
	if r.Jobs[0].Status != workerqueue.Succeeded || r.Jobs[0].Attempt != 2 || r.Jobs[0].Deadline != nil || r.Jobs[0].ResultReceipt == nil ||
		r.Jobs[0].ResultReceipt.SHA256 != hex.EncodeToString(sum[:]) || r.Jobs[0].ResultReceipt.Bytes != int64(len(expected)) || r.WorkerOutputPorts["count"] != al.Int {
		t.Fatal(r)
	}
	advance(worker)
	r = read()
	if r.Failed != 1 || r.Admitted != 1 || r.LastScheduleError == nil || *r.LastScheduleError != al.Temporary || r.TargetSettled {
		t.Fatal(r)
	}
	clock.now = clock.now.Add(time.Second)
	advance(worker)
	advance(worker)
	r = read()
	if !r.TargetSettled || r.Ticks != 3 || r.WorkerSucceeded != 2 || r.Failed != 1 || r.WorkerPending != 0 || len(r.Jobs) != 2 {
		t.Fatal(r)
	}
	before := stateBytes(t, db)
	if rr, e := inspect(2); !al.Is(e, al.Conflict) || rr.Schema != 0 || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal(rr, e)
	}
	// A canonical but incorrectly typed result is not a valid receipt.
	if e := db.Update(func(st *al.State) error {
		key := "workerqueue/v1/job/" + r.Jobs[0].Job
		var row map[string]json.RawMessage
		if e := json.Unmarshal(st.Data[key], &row); e != nil {
			return e
		}
		row["Result"] = json.RawMessage(`{"count":"secret-invalid","slot":100}`)
		wire, e := json.Marshal(row)
		st.Data[key] = wire
		return e
	}); e != nil {
		t.Fatal(e)
	}
	before = stateBytes(t, db)
	if rr, e := inspect(3); !al.Is(e, al.Conflict) || rr.Schema != 0 || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal(rr, e)
	}
}
