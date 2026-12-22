package main

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextControlCLI(t *testing.T) {
	var r al.Registry
	var mu sync.Mutex
	var calls []string
	add := func(name string, kind al.Kind, effect al.Effect) {
		t.Helper()
		spec := al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"value": al.String}, Output: kind, Effect: effect}
		if effect != al.Pure {
			spec.Capabilities = []string{"fixture.read"}
		}
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			mu.Lock()
			calls = append(calls, name)
			mu.Unlock()
			if kind == al.Int {
				return int64(0), nil
			}
			return name + ":" + in["value"].(string), nil
		}}); e != nil {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"yes", "no", "default", "blue", "green"} {
		add(name, al.String, al.Pure)
	}
	add("read", al.String, al.Read)
	add("number", al.Int, al.Pure)
	for _, tc := range []struct {
		name, statement, want, hit string
		code                       al.Code
		compile                    bool
	}{
		{"if_true", `if x when true then fixture.yes@1.0.0 else fixture.no@1.0.0(value = "v");`, "yes:v", "yes", "", false},
		{"if_false", `if x when false then fixture.yes@1.0.0 else fixture.no@1.0.0(value = "v");`, "no:v", "no", "", false},
		{"switch_match", `switch x when "green" default fixture.default@1.0.0 case blue = fixture.blue@1.0.0 case green = fixture.green@1.0.0(value = "v");`, "green:v", "green", "", false},
		{"switch_default", `switch x when "red" default fixture.default@1.0.0 case blue = fixture.blue@1.0.0 (value = "v");`, "default:v", "default", "", false},
		{"assert_true", `assert x when true then fixture.yes@1.0.0(value = "v");`, "yes:v", "yes", "", false},
		{"assert_false", `assert x when false then fixture.yes@1.0.0(value = "v");`, "", "", al.Invalid, false},
		{"unchosen_read", `if x when true then fixture.yes@1.0.0 else fixture.read@1.0.0(value = "v");`, "", "", al.Denied, true},
		{"incompatible_branch", `if x when true then fixture.yes@1.0.0 else fixture.number@1.0.0(value = "v");`, "", "", al.Invalid, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			calls = nil
			mu.Unlock()
			path := writeTextSource(t, fmt.Sprintf("loom 1; formula control; %s output result = $steps.x;", tc.statement))
			command := "run-text"
			if tc.compile {
				command = "compile-text"
			}
			got, e := textCommand(context.Background(), r.Snapshot(), []string{command, path})
			if tc.code != "" {
				if !al.Is(e, tc.code) {
					t.Errorf("error = %v, want %s", e, tc.code)
				}
			} else if want := (al.Inputs{"result": tc.want}); e != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("result = %v, %v; want %v", got, e, want)
			}
			var wantCalls []string
			if tc.hit != "" {
				wantCalls = []string{tc.hit}
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(calls, wantCalls) {
				t.Errorf("calls = %v; want %v", calls, wantCalls)
			}
		})
	}
}
