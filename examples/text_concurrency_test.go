package main

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestTextConcurrencyExamples(t *testing.T) {
	for _, name := range []string{"bulk-check", "text-parallel"} {
		t.Run(name, func(t *testing.T) {
			j, in, err := compileSource(name, false)
			if err != nil {
				t.Fatal(err)
			}
			l, lin, err := compileSource(name, true)
			if err != nil {
				t.Fatal(err)
			}
			if j.Hash() != l.Hash() || !bytes.Equal(j.Canonical(), l.Canonical()) || !reflect.DeepEqual(in, lin) {
				t.Fatal("text and JSON compile to different plans")
			}
			if _, err := demoSource(name, true); err != nil {
				t.Fatal(err)
			}
			t.Log(j.Hash())
			if name != "bulk-check" {
				return
			}
			empty, err := l.Run(context.Background(), al.Inputs{"rows": []any{}})
			if err != nil || !reflect.DeepEqual(empty, al.Inputs{"results": []any{}, "errors": []any{}}) {
				t.Fatalf("empty map: %#v %v", empty, err)
			}
		})
	}
}

func TestTextMapRejectsEffectTarget(t *testing.T) {
	r := new(al.Registry)
	if err := register(r); err != nil {
		t.Fatal(err)
	}
	f, err := textdsl.Parse([]byte(
		"loom 1; formula no-effect; input rows: records; " +
			"map checks workers 1 batch 1 then sample.approve@1.0.0(items = $inputs.rows); " +
			"output checks = $steps.checks;"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := al.Compile(r.Snapshot(), f); !al.Is(err, al.Denied) {
		t.Fatalf("effect target: %v", err)
	}
}
