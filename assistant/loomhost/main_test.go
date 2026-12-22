package main

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHost(t *testing.T) {
	s := newService()
	ctx := context.Background()
	fixture := func(name string) []byte {
		b, e := os.ReadFile("../server/loom_examples/" + name + ".json")
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	q := request{Protocol: 1, Run: "sample", Action: "run", Document: fixture("flow.loom"), Input: fixture("input")}
	result, e := s.handle(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	want, e := al.Decode(fixture("expected"))
	if e != nil || !reflect.DeepEqual(want, result.(al.Inputs)["outputs"]) {
		t.Fatal(result, e)
	}
	f := al.New("statuses", al.Ports{})
	f.Outputs["rows"] = f.Add("tasks", "assistant.statuses@1.0.0", al.Args{})
	q.Document, _ = json.Marshal(f)
	q.Input = []byte("{}")
	if _, e = s.handle(ctx, q); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	q.Statuses = &[]taskStatus{{"test", "open"}}
	if _, e = s.handle(ctx, q); e != nil {
		t.Fatal(e)
	}
	f.Steps[0].Use = "unsafe.write@1.0.0"
	q.Document, _ = json.Marshal(f)
	if _, e = s.handle(ctx, q); e == nil {
		t.Fatal("unknown action")
	}
}
