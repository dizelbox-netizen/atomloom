package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHistorySeedsAndRecordsOnlyChangedObservations(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	h := al.Inputs{}
	call := func(key string, at int64, cap int64, rows ...any) {
		t.Helper()
		v, e := c.Invoke(context.Background(), "history."+key+"@1.0.0", al.Inputs{"history": h, "rows": rows, "key": "id", "value": "amount", "point_value": "price", "at": at, "capacity": cap}, al.Limits{})
		if e != nil {
			t.Fatal(e)
		}
		h = v.(al.Inputs)
	}
	item := func(id string, value int64) al.Inputs { return al.Inputs{"id": id, "amount": value} }
	call("seed_int_points", 100, 2, item("a", 10), item("b", 99))
	call("append_int_changes", 101, 2, item("a", 10))
	call("append_int_changes", 101, 2, item("a", 12))
	call("append_int_changes", 90, 2, item("a", 13))
	want := al.Inputs{"a": []any{al.Inputs{"at": int64(101), "price": int64(12)}, al.Inputs{"at": int64(101), "price": int64(13)}}, "b": []any{al.Inputs{"at": int64(100), "price": int64(99)}}}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("%#v != %#v", h, want)
	}
}
