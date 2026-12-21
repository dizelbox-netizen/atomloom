package process_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestCadence(t *testing.T) {
	base := time.Unix(30, 0)
	w := process.Watch{Threshold: 2, Debounce: time.Second, Cooldown: 3 * time.Second, Expires: base.Add(10 * time.Second)}
	for _, v := range []struct {
		at, value int64
		want      []string
	}{
		{0, 1, []string{"baseline"}}, {1, 2, nil}, {2, 2, []string{"changed", "rise", "threshold"}},
		{3, 0, nil}, {4, 0, nil}, {5, 0, []string{"changed", "fall"}}, {10, 2, []string{"expired"}},
	} {
		got := w.Observe(base.Add(time.Duration(v.at)*time.Second), &v.value)
		if !slices.Equal(got, v.want) {
			t.Fatal(v, got)
		}
	}
	for _, mode := range []string{"skip", "queue", "parallel"} {
		got, e := process.Admit(mode, 1, 2)
		if e != nil || mode == "parallel" && got != "start" || mode != "parallel" && got != mode {
			t.Fatal(mode, got, e)
		}
	}
	next, err := process.NextInterval(base, base.Add(10*time.Second), 3*time.Second, false)
	if err != nil || !next.Equal(base.Add(12*time.Second)) {
		t.Fatal(next, err)
	}
}

type stream func(string) (process.Message, error)

func (s stream) Next(_ context.Context, cursor string) (process.Message, error) { return s(cursor) }
func TestTransactionalCursor(t *testing.T) {
	h := process.Host{DB: &al.Memory{}}
	msg := process.Message{ID: "sample", Stream: "s", At: time.Now(), Cursor: "new"}
	apply := func(s *al.State, m process.Message) error { s.Data["result"] = json.RawMessage("true"); return nil }
	attempts := 0
	source := stream(func(old string) (process.Message, error) {
		attempts++
		if attempts < 3 && old != "" || attempts == 3 && old != "new" {
			t.Fatal("wrong cursor", old)
		}
		return msg, nil
	})
	if ok, e := h.Poll(context.Background(), "s", source, time.Hour, func(s *al.State, m process.Message) error {
		apply(s, m)
		return al.Reject(al.Temporary)
	}); ok || !al.Is(e, al.Temporary) {
		t.Fatal(ok, e)
	}
	for i := range 2 {
		ok, e := h.Poll(context.Background(), "s", source, time.Hour, apply)
		if e != nil || ok != (i == 0) {
			t.Fatal(i, e)
		}
	}
	msg.ID = "late"
	msg.At = msg.At.Add(-time.Hour)
	if ok, e := h.Accept(msg, time.Minute, apply); ok || !al.Is(e, al.Conflict) {
		t.Fatal(ok, e)
	}
}
