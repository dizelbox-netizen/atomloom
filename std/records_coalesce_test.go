package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestRecordCoalesceFields(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(rows, fields []any) (any, error) {
		return c.Invoke(context.Background(), "records.coalesce_fields@1.0.0",
			al.Inputs{"rows": rows, "fields": fields, "output": "out", "source": "chosen"}, al.Limits{})
	}
	fields := []any{"primary", "backup"}
	first := al.Inputs{"primary": nil, "backup": int64(9223372036854775807)}
	rows := []any{first, al.Inputs{"primary": false, "backup": "unused"}, al.Inputs{"primary": nil}, al.Inputs{}}
	want := []any{
		al.Inputs{"primary": nil, "backup": int64(9223372036854775807), "out": int64(9223372036854775807), "chosen": "backup"},
		al.Inputs{"primary": false, "backup": "unused", "out": false, "chosen": "primary"},
		al.Inputs{"primary": nil, "out": nil, "chosen": "primary"},
		al.Inputs{},
	}
	if v, e := invoke(rows, fields); e != nil || !reflect.DeepEqual(v, want) || len(first) != 2 {
		t.Fatal(v, e)
	}
	for _, bad := range [][]any{{}, {"out"}, {"primary", "primary"}, {true}} {
		if v, e := invoke(rows, bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := invoke([]any{first, al.Inputs{"chosen": nil}}, fields); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
}
