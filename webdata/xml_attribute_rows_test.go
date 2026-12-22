package webdata

import (
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestXMLAttributeRowsKeepsDistinctNamespacesAndMissingFields(t *testing.T) {
	var atoms al.Registry
	if err := registerXMLFeeds(&atoms); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: atoms.Snapshot()}
	path := []any{al.Inputs{"namespace": "records", "local": "rows"}, al.Inputs{"namespace": "records", "local": "item"}}
	column := func(field, ns, local string) any { return al.Inputs{"field": field, "namespace": ns, "local": local} }
	first := column("plain_id", "", "id")
	ns := column("linked_id", "identifiers", "id")
	state := column("state", "identifiers", "status")
	const source = `<rows xmlns="records" xmlns:p="identifiers"><item id="01" p:id="11" p:status=""/><item p:id="22"/><other id="ignore"/><item id="03"/></rows>`
	run := func(cols []any) (any, error) {
		return c.Invoke(t.Context(), "xml.attribute_rows@1.0.0", al.Inputs{"text": source, "path": path, "columns": cols}, al.Limits{})
	}
	got, e := run([]any{first, ns, state})
	want := []any{
		al.Inputs{"plain_id": "01", "linked_id": "11", "state": ""},
		al.Inputs{"plain_id": nil, "linked_id": "22", "state": nil},
		al.Inputs{"plain_id": "03", "linked_id": nil, "state": nil},
	}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v / %v", got, e)
	}
	for _, cols := range [][]any{{}, {first, first}, {column("x", "", "*")}} {
		if got, e := run(cols); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("invalid columns accepted: %v %v", got, e)
		}
	}
}
