package workerqueue

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestReadResultExactAndReadOnly(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	db := new(al.Memory)
	s := testSnapshot(t)
	q, e := New(db, s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "explicit", math.MaxInt64, 2)
	testSubmit(t, q, "another", 7, 2)
	view := func() al.State {
		t.Helper()
		var out al.State
		if e := db.View(func(s al.State) error { out = s; return nil }); e != nil {
			t.Fatal(e)
		}
		return out
	}
	if _, e = ReadResult(db, "explicit"); !al.Is(e, al.Temporary) {
		t.Fatalf("queued: %v", e)
	}
	a := testClaim(t, q, "node-a", "explicit")
	if _, e = ReadResult(db, a.Job); !al.Is(e, al.Temporary) {
		t.Fatalf("running: %v", e)
	}
	result := executeAssignment(t, s, a)
	if _, e = q.Finish(ctx, "node-a", a.Job, completion(a, string(result), "")); e != nil {
		t.Fatal(e)
	}
	before := view()
	got, e := ReadResult(db, a.Job)
	want := JobResult{Job: a.Job, Status: Succeeded, Result: al.Inputs{"result": int64(math.MaxInt64)}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("result %+v %v", got, e)
	}
	got.Result["result"] = int64(0)
	again, e := ReadResult(db, a.Job)
	if e != nil || !reflect.DeepEqual(again, want) || !reflect.DeepEqual(before, view()) {
		t.Fatalf("owner result alias/state mutation: %+v %v", again, e)
	}
	raw, e := json.Marshal(again)
	if e != nil || strings.Contains(string(raw), a.Token) || strings.Contains(string(raw), "another") || strings.Contains(string(raw), "test.value") {
		t.Fatal("non-result record data exposed")
	}
	if _, e = ReadResult(db, "another"); !al.Is(e, al.Temporary) {
		t.Fatalf("read selected wrong job: %v", e)
	}
	if _, e = ReadResult(db, "Explicit"); !al.Is(e, al.Unavailable) {
		t.Fatalf("case-insensitive read unexpectedly matched: %v", e)
	}
	if _, e = ReadResult(db, "../explicit"); !al.Is(e, al.Invalid) {
		t.Fatalf("non-ID argument: %v", e)
	}

	var index manifest
	if e = json.Unmarshal(before.Data[stateKey], &index); e != nil {
		t.Fatal(e)
	}
	orphan := before
	orphan.Data = map[string]json.RawMessage{}
	for k, v := range before.Data {
		orphan.Data[k] = v
	}
	index.IDs = []string{"another"}
	orphan.Data[stateKey], e = json.Marshal(index)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = InspectResult(orphan, a.Job); !al.Is(e, al.Unavailable) {
		t.Fatalf("returned job absent from index: %v", e)
	}
	if e = q.Cancel(ctx, "another"); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadResult(db, "another"); !al.Is(e, al.Unavailable) {
		t.Fatalf("canceled job returned a result: %v", e)
	}
	if _, e = q.PruneTerminal(ctx, clock.Now(), 1); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadResult(db, a.Job); !al.Is(e, al.Unavailable) {
		t.Fatalf("pruned result returned: %v", e)
	}
}
