package workerqueue

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestInspectQueueMetadataOnly(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	db := new(al.Memory)
	s := testSnapshot(t)
	if _, e := Inspect(db); !al.Is(e, al.Unavailable) {
		t.Fatalf("missing queue inspected: %v", e)
	}
	q, e := New(db, s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "private-succeeded", 45190, 2)
	success := testClaim(t, q, "node-a", "private-succeeded")
	if _, e = q.Finish(ctx, "node-a", success.Job, completion(success, `{"result":45190}`, "")); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "private-retrying", 2, 2)
	retry := testClaim(t, q, "node-a", "private-retrying")
	if _, e = q.Finish(ctx, "node-a", retry.Job, completion(retry, "", al.Temporary)); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "private-rejected", 3, 2)
	reject := testClaim(t, q, "node-a", "private-rejected")
	if _, e = q.Finish(ctx, "node-a", reject.Job, completion(reject, "", al.Failed)); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "private-canceled", 4, 2)
	if e = q.Cancel(ctx, "private-canceled"); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "private-next", 5, 2)
	run := testClaim(t, q, "node-b", "private-next")
	testSubmit(t, q, "private-queued", 6, 2)

	view := func() al.State {
		t.Helper()
		var state al.State
		if e := db.View(func(s al.State) error { state = s; return nil }); e != nil {
			t.Fatal(e)
		}
		return state
	}
	before := view()
	got, e := Inspect(db)
	after := view()
	want := Diagnostics{Status: "ok", Retained: 6, RetainedLimit: maxJobs, RetiredLimit: maxRetired,
		Counts: StatusCounts{Queued: 1, Running: 1, Retrying: 1, Succeeded: 1, Rejected: 1, Canceled: 1}}
	if e != nil || got != want || !reflect.DeepEqual(before, after) {
		t.Fatalf("diagnostics %+v %v or store changed", got, e)
	}
	raw, e := json.Marshal(got)
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"private-", "node-a", "node-b", run.Token, "45190", "test.value", "result", "inputs", "paths"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("diagnostics exposed non-metadata field")
		}
	}

	for _, trial := range []struct {
		at                            time.Time
		active, expired, due, waiting int
	}{
		{clock.Now(), 1, 0, 0, 1},
		{clock.Now().Add(cfg.RetryDelay), 1, 0, 1, 0},
		{run.LeaseUntil.Add(-time.Nanosecond), 1, 0, 1, 0},
		{run.LeaseUntil, 0, 1, 1, 0},
	} {
		gotTimed, err := InspectStateAt(before, trial.at)
		wantTimed := want
		wantTimed.Leases = &LeaseOverview{trial.at.UTC(), trial.active, trial.expired, trial.due, trial.waiting}
		if err != nil || !reflect.DeepEqual(gotTimed, wantTimed) || !reflect.DeepEqual(before, view()) {
			t.Fatalf("timed check %+v %v at %v", gotTimed, err, trial.at)
		}
	}

	clock.add(cfg.Lease)
	// No tick/claim occurs, so diagnostics does not advance the expired lease.
	got, e = Inspect(db)
	if e != nil || got.Counts.Running != 1 || !reflect.DeepEqual(before, view()) {
		t.Fatalf("inspection advanced the queue %+v %v", got, e)
	}
	before.Data[jobPrefix+run.Job] = json.RawMessage(`{"Job":"private-next","Status":"unknown"}`)
	if partial, e := InspectState(before); !al.Is(e, al.Conflict) || partial != (Diagnostics{}) {
		t.Fatalf("unknown status %+v %v", partial, e)
	}
}
