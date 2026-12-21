package atomloom_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func echo() al.Func {
	return al.Func{Descriptor: al.Spec{Name: "demo.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { return in["n"], nil }}
}

func TestSDK(t *testing.T) {
	var r al.Registry
	a := echo()
	if e := r.Register(a); e != nil {
		t.Fatal(e)
	}
	if !errors.Is(r.Register(a), &al.Error{Code: al.Conflict}) {
		t.Fatal("duplicate")
	}
	a.Descriptor.Inputs["n"] = al.Bool
	var w sync.WaitGroup
	for range 16 {
		w.Add(1)
		go func() {
			defer w.Done()
			c := r.Snapshot().Catalog()
			if c[0].Inputs["n"] != al.Int {
				t.Error("mutation")
			}
			delete(c[0].Inputs, "n")
		}()
	}
	w.Wait()
	a.Descriptor.Version = "1"
	if !al.Is(r.Register(a), al.Version) {
		t.Fatal("version")
	}
	a.Descriptor.Version = "2.0.0"
	a.Descriptor.Effect = "weird"
	if !al.Is(r.Register(a), al.Denied) {
		t.Fatal("effect")
	}
	for _, s := range []string{`{"x":1,"x":2}`, "9223372036854775808", "1.2", "false true"} {
		if _, e := al.Decode([]byte(s)); e == nil {
			t.Error(s)
		}
	}
	n, e := al.Decode([]byte("9223372036854775807"))
	if e != nil || n != int64(9223372036854775807) {
		t.Fatal(n, e)
	}
}
