package process_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

type changingInput struct{ count int }

func (m *changingInput) MarshalJSON() ([]byte, error) {
	m.count++
	if m.count == 1 {
		return []byte("7"), nil
	}
	return []byte(`"unexpected"`), nil
}

func TestWorkerFreezesFirstValidatedData(t *testing.T) {
	m := &changingInput{}
	p := waitPlan(t, "marshal-once")
	h := process.Host{DB: &al.Memory{}, Clock: &waitClock{time.Unix(10, 0)}}
	r, e := h.StartWorker("marshal", p, al.Inputs{"amount": m}, 1)
	if e != nil || m.count != 1 {
		t.Fatal(m.count, e)
	}
	r, e = h.TickWorker(context.Background(), r.ID, r.Revision, p, func(_ context.Context, w process.Work) (process.WorkResult, error) {
		if !bytes.Equal(w.Inputs, []byte(`{"amount":7}`)) {
			t.Fatal(string(w.Inputs))
		}
		return process.WorkResult{Binding: w.Binding, PlanHash: w.PlanHash, Outputs: json.RawMessage(`{"value":14}`)}, nil
	}, time.Second)
	if e != nil || r.Status != process.Succeeded {
		t.Fatal(r, e)
	}
}

func TestWorkerCanceledDoesNotDispatchOrCommit(t *testing.T) {
	p := waitPlan(t, "cancel")
	h := process.Host{DB: &al.Memory{}, Clock: &waitClock{time.Unix(10, 0)}}
	r, e := h.StartWorker("cancel", p, al.Inputs{"amount": int64(2)}, 2)
	if e != nil {
		t.Fatal(e)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e = h.TickWorker(ctx, r.ID, r.Revision, p, func(context.Context, process.Work) (process.WorkResult, error) {
		t.Fatal("dispatched already canceled request")
		return process.WorkResult{}, nil
	}, time.Second); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	ctx, stop = context.WithCancel(context.Background())
	defer stop()
	if _, e = h.TickWorker(ctx, r.ID, r.Revision, p, func(_ context.Context, w process.Work) (process.WorkResult, error) {
		stop()
		return process.WorkResult{Binding: w.Binding, PlanHash: w.PlanHash, Outputs: json.RawMessage(`{"value":4}`)}, nil
	}, time.Second); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	latest, e := h.Get(r.ID)
	if e != nil || latest.Status != process.Running || len(latest.Results) != 0 {
		t.Fatal(latest, e)
	}
}
