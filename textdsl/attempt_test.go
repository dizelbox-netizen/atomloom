package textdsl_test

import (
	"context"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestAttemptDoesNotHideDenial(t *testing.T) {
	for _, entry := range []struct {
		code   al.Code
		caught bool
	}{{al.Unavailable, true}, {al.Invalid, true}, {al.Denied, false}, {al.Canceled, false}, {al.Limit, false}} {
		var r al.Registry
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.String, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) { return nil, al.Reject(entry.code) }}); e != nil {
			t.Fatal(e)
		}
		f, e := textdsl.Parse([]byte(`loom 1; formula either; attempt response then test.read@1.0.0(); output response = $steps.response;`))
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(r.Snapshot(), f)
		if e != nil {
			t.Fatal(e)
		}
		result, e := p.Run(context.Background(), al.Inputs{})
		if !entry.caught {
			if !al.Is(e, entry.code) {
				t.Fatal(entry, e)
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		got := result["response"].(al.Inputs)
		if got["ok"] != false || got["value"] != nil || got["code"] != string(entry.code) {
			t.Fatal(got)
		}
	}
}
