package webdata

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestOpenAPIDeclaredAtoms(t *testing.T) {
	var r al.Registry
	if e := registerOpenAPIDeclared(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, text, method, path string) (any, error) {
		in := al.Inputs{"text": text}
		if op == "select_operation" {
			in["method"], in["path"] = method, path
		}
		return c.Invoke(context.Background(), "openapi."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	const contract = `{
		"openapi":"3.1.0",
		"info":{"description":"unrelated synthetic marker"},
		"servers":[{"url":"https://ignored.invalid"}],
		"components":{"schemas":{"example":{"$ref":"https://ignored.invalid/schema"}}},
		"paths":{
			"/api/status":{"summary":"omitted","x-reader":"omitted","get":{"operationId":"readStatus","description":"unrelated"}},
			"/api/report":{"post":{"operationId":"buildReport","responses":{}},"head":{}},
			"/api/item/{id}":{"get":{"operationId":"readItem"}},
			"x-ignore":"not an operation"
		}
	}`
	row := func(method, path string, id any) al.Inputs {
		return al.Inputs{"method": method, "path": path, "operation_id": id}
	}
	want := []any{row("GET", "/api/item/{id}", "readItem"), row("HEAD", "/api/report", nil), row("POST", "/api/report", "buildReport"), row("GET", "/api/status", "readStatus")}
	got, e := call("operations", contract, "", "")
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	got, e = call("select_operation", contract, "POST", "/api/report")
	if e != nil || !reflect.DeepEqual(got, want[2]) {
		t.Fatal(got, e)
	}
	got, e = call("select_operation", contract, "GET", "/api/item/{id}")
	if e != nil || !reflect.DeepEqual(got, want[0]) {
		t.Fatal(got, e)
	}
	docWith := func(paths al.Inputs) string {
		b, e := json.Marshal(al.Inputs{"openapi": "3.0.3", "paths": paths})
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	paths := make(al.Inputs, openAPIDeclaredPaths+1)
	for i := 0; i <= openAPIDeclaredPaths; i++ {
		paths[fmt.Sprintf("/p%d", i)] = al.Inputs{}
	}
	tooManyOps := al.Inputs{}
	eightOps := al.Inputs{"get": al.Inputs{}, "delete": al.Inputs{}, "head": al.Inputs{}, "options": al.Inputs{}, "post": al.Inputs{}, "put": al.Inputs{}, "patch": al.Inputs{}, "trace": al.Inputs{}}
	for i := 0; i < openAPIDeclaredOps/8+1; i++ {
		tooManyOps[fmt.Sprintf("/p%d", i)] = eightOps
	}
	for _, p := range []struct {
		op, text, method, path string
		code                   al.Code
	}{
		{"select_operation", contract, "GET", "/api/item/42", al.Unavailable},
		{"select_operation", contract, "POST", "/api/status", al.Unavailable},
		{"select_operation", contract, "get", "/api/status", al.Invalid},
		{"select_operation", contract, "GET", "/api/status?query", al.Invalid},
		{"operations", `{"openapi":"2.0.0","paths":{}}`, "", "", al.Version},
		{"operations", `{"openapi":"3.1.01","paths":{}}`, "", "", al.Version},
		{"operations", `{"openapi":"3.1.0","paths":[]}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"$ref":"#/components/x"}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"get":{"$ref":"https://ignored.invalid/info"}}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"poſt":{}}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"GET":{}}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"unknown":{}}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"get":null}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"get":{"operationId":null}}}}`, "", "", al.Invalid},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"get":{"operationId":""}}}}`, "", "", al.Invalid},
		{"select_operation", `{"openapi":"3.1.0","paths":{"/x":{"get":{"operationId":"one"}},"/y":{"post":{"operationId":"one"}}}}`, "GET", "/x", al.Conflict},
		{"operations", `{"openapi":"3.1.0","paths":{"/x":{"get":{},"get":{}}}}`, "", "", al.Invalid},
		{"operations", docWith(paths), "", "", al.Limit},
		{"operations", docWith(tooManyOps), "", "", al.Limit},
		{"operations", docWith(al.Inputs{"/" + strings.Repeat("a", openAPIDeclaredField): al.Inputs{}}), "", "", al.Limit},
		{"operations", strings.Repeat(" ", openAPIDeclaredBytes+1), "", "", al.Limit},
	} {
		got, e := call(p.op, p.text, p.method, p.path)
		if got != nil || !al.Is(e, p.code) {
			t.Fatalf("%s want %s got %T (%v)", p.op, p.code, got, e)
		}
		if strings.Contains(e.Error(), "ignored.invalid") {
			t.Fatal("metadata leaked", e)
		}
	}
	got, e = call("operations", docWith(al.Inputs{}), "", "")
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
}
