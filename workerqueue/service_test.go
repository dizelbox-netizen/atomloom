package workerqueue

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"testing"
	"time"
)

func TestClaimPinnedIgnoresUnrelatedExpiredLease(t *testing.T) {
	ctx := context.Background()
	db := new(al.Memory)
	clock := new(testClock)
	clock.add(time.Second)
	q, e := New(db, testSnapshot(t), clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "other", 1, 1)
	a := testClaim(t, q, "node-a", "other")
	p := testSubmit(t, q, "own", 2, 2)
	clock.add(cfg.Lease)
	read := func() []byte {
		var b []byte
		if e := db.View(func(s al.State) error { b = bytes.Clone(s.Data[jobPrefix+"other"]); return nil }); e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := read()
	pin := JobPin{p.Job, p.PlanHash, p.TaskHash}
	wrong := pin
	wrong.TaskSHA256 = a.TaskHash
	if _, ok, e := q.ClaimPinned(ctx, "node-a", wrong); ok || !al.Is(e, al.Conflict) {
		t.Fatal(ok, e)
	}
	first, ok, e := q.ClaimPinned(ctx, "node-a", pin)
	if e != nil || !ok || first.Job != "own" {
		t.Fatal(first, ok, e)
	}
	if !bytes.Equal(before, read()) {
		t.Fatal("foreign expired lease changed")
	}
	if _, ok, e = q.ClaimPinned(ctx, "node-b", pin); e != nil || ok {
		t.Fatal(ok, e)
	}
	clock.add(cfg.Lease)
	second, ok, e := q.ClaimPinned(ctx, "node-b", pin)
	if e != nil || !ok || second.Attempt != 2 || first.Token == second.Token {
		t.Fatal(second, ok, e)
	}
	if _, e = q.Finish(ctx, "node-a", pin.Job, completion(first, `{"result":2}`, "")); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = q.Finish(ctx, "node-b", pin.Job, completion(second, `{"result":2}`, "")); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(before, read()) {
		t.Fatal("foreign expired lease changed")
	}
	s, e := q.Get("own")
	if e != nil || s.Status != Succeeded || !json.Valid(s.Result) {
		t.Fatal(s, e)
	}
}
