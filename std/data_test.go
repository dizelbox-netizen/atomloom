package std

import (
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestData(t *testing.T) {
	rows, e := parseCSV(al.Inputs{"text": "name,value\nx,=1\n"})
	if e != nil {
		t.Fatal(e)
	}
	if s, e := exportCSV(al.Inputs{"rows": rows, "columns": []any{"name", "value"}}); e != nil || s != "name,value\nx,'=1\n" {
		t.Fatal(s, e)
	}
	if _, e := parseCSV(al.Inputs{"text": "v,v\nx,y"}); e == nil {
		t.Fatal()
	}
	values := []any{al.Inputs{"id": "a", "v": int64(2)}, al.Inputs{"id": "b", "v": int64(2)}}
	i := al.Inputs{"rows": values, "key": "v"}
	if n, e := sum(i); e != nil || n != int64(4) {
		t.Fatal(n)
	}
	a, _ := sortBy(i)
	if a.([]any)[0].(al.Inputs)["id"] != "a" {
		t.Fatal("tie")
	}
	i["key"] = "id"
	i["right"] = values
	if a, e := join(i); e != nil || len(a.([]any)) != 2 {
		t.Fatal(a, e)
	}
	if a, e := group(i); e != nil || a.(map[string]int64)["b"] != 1 {
		t.Fatal(a, e)
	}
}
