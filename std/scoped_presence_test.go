package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestScopedPresenceDoesNotTreatPartialAbsenceAsConfirmed(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	item := func(source, id string) al.Inputs { return al.Inputs{"source": source, "id": id, "price": int64(400)} }
	result := func(s, k, state string) al.Inputs { return al.Inputs{"scope": s, "key": k, "state": state} }
	in := al.Inputs{"scope_field": "source", "key_field": "id",
		"before":   []any{item("incomplete", "same"), item("unlisted", "x"), item("full", "same"), item("full", "retained")},
		"observed": []any{item("full", "retained"), item("incomplete", "fresh")},
		"coverage": []any{al.Inputs{"scope": "full", "complete": true}, al.Inputs{"scope": "incomplete", "complete": false}},
	}
	call := func() (any, error) {
		return c.Invoke(context.Background(), "records.scoped_presence@1.0.0", in, al.Limits{})
	}
	want := []any{result("full", "retained", "observed"), result("full", "same", "not_observed_in_complete_scope"),
		result("incomplete", "fresh", "new"), result("incomplete", "same", "unverified"), result("unlisted", "x", "unverified")}
	got, err := call()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("presence: %#v %v", got, err)
	}
	in["observed"] = []any{item("full", "x"), item("full", "x")}
	if got, err = call(); got != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("duplicate identity: %#v %v", got, err)
	}
	in["observed"] = []any{}
	in["coverage"] = []any{al.Inputs{"scope": "full", "complete": true}, al.Inputs{"scope": "full", "complete": false}}
	if got, err = call(); got != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("ambiguous coverage: %#v %v", got, err)
	}
	in["coverage"] = []any{al.Inputs{"scope": "full", "complete": "yes"}}
	if got, err = call(); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("untyped coverage: %#v %v", got, err)
	}
	in["coverage"] = []any{}
	in["observed"] = []any{item("full", strings.Repeat("x", 257))}
	if got, err = call(); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("unbounded key: %#v %v", got, err)
	}
}
