package process

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPrefixTaskReviewRestartAndProfileFences(t *testing.T) {
	ctx := t.Context()
	var calls int
	p := prefixTestPlan(t, "task", func(context.Context, string) error { calls++; return nil })
	limits := prefixTestLimits()
	nonce := strings.Repeat("a", 64)
	in := al.Inputs{"n": int64(math.MinInt64)}
	alternate := al.Inputs{"n": int64(11)}
	owner, other := &al.Memory{}, &al.Memory{}
	h, otherHost := PrefixHost{DB: owner}, PrefixHost{DB: other}
	a, e := ReviewPrefixTask(ctx, "same", p, in, limits, 1, nonce)
	if e != nil || a.Revision != 0 || a.Done || a.Total != 3 || calls != 0 {
		t.Fatal(a, e, calls)
	}
	b, e := ReviewPrefixTask(ctx, "same", p, alternate, limits, 1, nonce)
	if e != nil || b.TaskSHA256 == a.TaskSHA256 || b.PlanSHA256 != a.PlanSHA256 {
		t.Fatal(b, e)
	}
	for _, test := range []struct {
		id      string
		lim     PrefixLimits
		workers int
		nonce   string
	}{
		{"other", limits, 1, nonce}, {"same", limits, 2, nonce}, {"same", limits, 1, strings.Repeat("b", 64)},
		{"same", PrefixLimits{Steps: 129, Bytes: 4096, Retries: 3, TimeoutMS: 5000}, 1, nonce},
	} {
		drift, e := ReviewPrefixTask(ctx, test.id, p, in, test.lim, test.workers, test.nonce)
		if e != nil || drift.TaskSHA256 == a.TaskSHA256 || calls != 0 {
			t.Fatal(test, drift, e, calls)
		}
	}
	if _, e = h.StartTask(ctx, "same", p, in, limits, 1, nonce, b.TaskSHA256); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = h.get("same"); !al.Is(e, al.Unavailable) {
		t.Fatal("wrong task created a record", e)
	}
	if _, e = h.StartTask(ctx, "same", p, in, limits, 1, nonce, a.TaskSHA256); e != nil {
		t.Fatal(e)
	}
	if _, e = otherHost.StartTask(ctx, "same", p, alternate, limits, 1, nonce, b.TaskSHA256); e != nil {
		t.Fatal(e)
	}
	if _, e = h.Start(ctx, "same", p, in, limits); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = h.Advance(ctx, "same", 1, p); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = h.Status("same"); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = h.Result("same"); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = h.ResultPinned("same", p.Hash(), 1); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = otherHost.AdvanceTask(ctx, "same", 1, p, a.TaskSHA256); !al.Is(e, al.Conflict) || calls != 0 {
		t.Fatal(e, calls)
	}
	if _, e = h.TaskResult("same", p.Hash(), a.TaskSHA256, 1); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	first, e := h.AdvanceTask(ctx, "same", 1, p, a.TaskSHA256)
	if e != nil || first.Completed != 1 || calls != 1 || first.TaskSHA256 != a.TaskSHA256 {
		t.Fatal(first, e, calls)
	}

	// Fresh owner handle addresses the same store, never a pointer to start inputs.
	delete(in, "n")
	restored := PrefixHost{DB: owner}
	for revision := uint64(2); revision <= 3; revision++ {
		if _, e = restored.AdvanceTask(ctx, "same", revision, p, a.TaskSHA256); e != nil {
			t.Fatal(e)
		}
	}
	for revision := uint64(1); revision <= 3; revision++ {
		if _, e = otherHost.AdvanceTask(ctx, "same", revision, p, b.TaskSHA256); e != nil {
			t.Fatal(e)
		}
	}
	got, e := restored.TaskResult("same", p.Hash(), a.TaskSHA256, 4)
	if e != nil || !got.Done || got.Total != 3 || got.Completed != 3 || got.TaskSHA256 != a.TaskSHA256 ||
		!reflect.DeepEqual(got.Result, al.Inputs{"n": int64(math.MinInt64 + 2)}) || calls != 6 {
		t.Fatal(got, e, calls)
	}
	val, e := otherHost.TaskResult("same", p.Hash(), b.TaskSHA256, 4)
	if e != nil || val.PrefixStatus != got.PrefixStatus || !reflect.DeepEqual(val.Result, al.Inputs{"n": int64(13)}) {
		t.Fatal(val, e)
	}
	if wrong, e := otherHost.TaskResult("same", p.Hash(), a.TaskSHA256, 4); !al.Is(e, al.Conflict) || wrong.Result != nil {
		t.Fatal(wrong, e)
	}
	if wrong, e := restored.TaskResult("same", p.Hash(), a.TaskSHA256, 3); !al.Is(e, al.Conflict) || wrong.Result != nil {
		t.Fatal(wrong, e)
	}
	if _, e = restored.ResultPinned("same", p.Hash(), 4); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if e = owner.View(func(s al.State) error {
		raw := s.Data[prefixKey("same")]
		if bytes.Contains(raw, []byte(nonce)) || bytes.Contains(raw, []byte(`"input":`)) || !bytes.Contains(raw, []byte(a.TaskSHA256)) {
			t.Fatal("nonce/input not cleared or bound identity lost")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	legacy := PrefixHost{DB: &al.Memory{}}
	if _, e = legacy.Start(ctx, "same", p, alternate, limits); e != nil {
		t.Fatal(e)
	}
	if _, e = legacy.TaskStatus("same", p.Hash(), b.TaskSHA256); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = legacy.AdvanceTask(ctx, "same", 1, p, b.TaskSHA256); !al.Is(e, al.Denied) || calls != 6 {
		t.Fatal(e, calls)
	}
	if _, e = legacy.Advance(ctx, "same", 1, p); e != nil || calls != 7 {
		t.Fatal(e, calls)
	}
}

func TestPrefixTaskConcurrentStartCorruptBindingAndCanceled(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	p := prefixTestPlan(t, "race", func(context.Context, string) error { calls.Add(1); return nil })
	h := PrefixHost{DB: &al.Memory{}}
	limits, nonce := prefixTestLimits(), strings.Repeat("9", 64)
	in := al.Inputs{"n": int64(23)}
	r, e := ReviewPrefixTask(ctx, "race", p, in, limits, 1, nonce)
	if e != nil {
		t.Fatal(e)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, e := h.StartTask(ctx, "race", p, in, limits, 1, nonce, r.TaskSHA256)
			errors <- e
		}()
	}
	close(start)
	wg.Wait()
	close(errors)
	passes, conflicts := 0, 0
	for e := range errors {
		switch {
		case e == nil:
			passes++
		case al.Is(e, al.Conflict):
			conflicts++
		default:
			t.Fatal(e)
		}
	}
	if passes != 1 || conflicts != 1 || calls.Load() != 0 {
		t.Fatal(passes, conflicts, calls.Load())
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = h.AdvanceTask(cancelled, "race", 1, p, r.TaskSHA256); !al.Is(e, al.Canceled) || calls.Load() != 0 {
		t.Fatal(e)
	}
	if e = h.DB.Update(func(st *al.State) error {
		q, e := prefixRead(*st, "race")
		if e != nil {
			return e
		}
		q.Limits.Steps++
		return prefixPut(st, q)
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = h.AdvanceTask(ctx, "race", 1, p, r.TaskSHA256); !al.Is(e, al.Conflict) || calls.Load() != 0 {
		t.Fatal(e, calls.Load())
	}
}

func TestPrefixTaskReviewNormalizesTypedInput(t *testing.T) {
	p := prefixTestPlan(t, "normalize", nil)
	r := prefixRecord{Status: PrefixStatus{ID: "unit", PlanSHA256: p.Hash()}, Limits: prefixBudget{PrefixLimits: prefixTestLimits()},
		Input: []byte(`{"n":9223372036854775807}`), TaskNonce: strings.Repeat("2", 64)}
	direct, e := r.taskHash()
	if e != nil {
		t.Fatal(e)
	}
	type marshaled = json.RawMessage
	for _, input := range []al.Inputs{{"n": int64(math.MaxInt64)}, {"n": marshaled("9223372036854775807")}} {
		got, e := ReviewPrefixTask(t.Context(), "unit", p, input, prefixTestLimits(), 1, r.TaskNonce)
		if e != nil || got.TaskSHA256 != direct {
			t.Fatal(got, e)
		}
	}
}
