package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWhereBool(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	trueRow, falseRow := al.Inputs{"ok": true}, al.Inputs{"ok": false}
	in := al.Inputs{"rows": []any{trueRow, falseRow, trueRow}, "field": "ok", "equals": false}
	got, e := c.Invoke(context.Background(), "records.where_bool@1.0.0", in, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{falseRow}) {
		t.Fatalf("select: %v %v", got, e)
	}
	in["rows"] = []any{falseRow, al.Inputs{"ok": "false"}}
	got, e = c.Invoke(context.Background(), "records.where_bool@1.0.0", in, al.Limits{})
	if got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("invalid after match: %v %v", got, e)
	}
}
