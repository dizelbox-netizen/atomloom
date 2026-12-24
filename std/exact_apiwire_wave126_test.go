package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"strings"
	"testing"
)

func TestAPIWireWave126Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/apiwire-wave126/input.json")
	want := read("../examples/apiwire-wave126/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"encode_query", w126EncodeQuery, []string{"rules", "values"}},
		{"bind_query", w126BindQuery, []string{"rules", "wire"}},
		{"encode_path", w126EncodePath, []string{"rule", "input"}},
		{"bind_path", w126BindPath, []string{"rule", "wire"}},
		{"encode_header", w126EncodeHeader, []string{"rule", "input"}},
		{"bind_header", w126BindHeader, []string{"rule", "wire"}},
		{"collisions", w126Collision, []string{"rules"}},
		{"expression", w126Expression, []string{"exchange", "expression"}},
		{"compare", w126Compare, []string{"before", "after", "witnesses"}},
		{"graphql_input", w126GraphInput, []string{"schema", "values"}},
		{"graphql_null", w126GraphNull, []string{"declarations", "error_paths", "envelope"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := json.Marshal(want[c.name])
			if !bytes.Equal(a, b) {
				t.Fatalf("got %s want %s", a, b)
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("input mutated")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled: %v %v", v, e)
			}
		})
	}
}
func TestAPIWireWave126Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{w126EncodeQuery, "{\"rules\":[{\"name\":\"filter\",\"style\":\"form\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"id\":\"string\",\"tag\":\"string\"},\"explode\":true,\"required\":true},{\"name\":\"id\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"int64\",\"fields\":{},\"explode\":true,\"required\":true}],\"values\":{\"filter\":{\"id\":\"x\",\"tag\":\"y\"},\"id\":[1]}}", al.Conflict},
		{w126EncodeQuery, "{\"rules\":[{\"name\":\"a\",\"style\":\"spaceDelimited\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":true}],\"values\":{\"a\":[\"a b\"]}}", al.Invalid},
		{w126BindQuery, "{\"rules\":[{\"name\":\"a\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":true}],\"wire\":\"a=%2c\"}", al.Invalid},
		{w126BindQuery, "{\"rules\":[{\"name\":\"ids\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"int64\",\"fields\":{},\"explode\":true,\"required\":true},{\"name\":\"filter\",\"style\":\"deepObject\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"active\":\"bool\",\"tag\":\"string\"},\"explode\":true,\"required\":true},{\"name\":\"sort\",\"style\":\"pipeDelimited\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":false},{\"name\":\"note\",\"style\":\"form\",\"kind\":\"scalar\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":false}],\"wire\":\"ids=-9223372036854775808&ids=9223372036854775807&filter%5Bactive%5D=false&filter%5Btag%5D=a%26b%2C%20c&sort=x%2Cy%7Cspace%20ok&note=&ids=1\"}", al.Invalid},
		{w126EncodePath, "{\"rule\":{\"name\":\"a\",\"style\":\"label\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":true,\"required\":true},\"input\":{\"value\":[\"x.y\"]}}", al.Invalid},
		{w126BindPath, "{\"rule\":{\"name\":\"params\",\"style\":\"matrix\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"flag\":\"bool\",\"num\":\"int64\"},\"explode\":true,\"required\":true},\"wire\":\";num=-7;flag=false\"}", al.Invalid},
		{w126EncodeHeader, "{\"rule\":{\"name\":\"h\",\"style\":\"simple\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"active\":\"bool\",\"n\":\"int64\"},\"explode\":true,\"required\":true},\"input\":{\"value\":{\"active\":false,\"n\":\"8\"}}}", al.Invalid},
		{w126BindHeader, "{\"rule\":{\"name\":\"h\",\"style\":\"simple\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"active\":\"bool\",\"n\":\"int64\"},\"explode\":true,\"required\":true},\"wire\":\"n=-8,active=false\"}", al.Invalid},
		{w126Collision, "{\"rules\":[{\"name\":\"dup\",\"style\":\"form\",\"kind\":\"scalar\",\"item\":\"int64\",\"fields\":{},\"explode\":false,\"required\":true},{\"name\":\"dup\",\"style\":\"form\",\"kind\":\"scalar\",\"item\":\"int64\",\"fields\":{},\"explode\":false,\"required\":true}]}", al.Conflict},
		{w126Expression, "{\"exchange\":{\"request\":{\"path\":{\"id\":7},\"query\":{\"page\":1},\"header\":{\"x-demo\":\"hello\"},\"method\":\"GET\",\"body\":null},\"response\":{\"status\":200,\"header\":{},\"body\":{\"data\":[{\"x\":null}]}}},\"expression\":\"$response.body#/bad~2\"}", al.Invalid},
		{w126Compare, "{\"before\":[{\"name\":\"filter\",\"style\":\"form\",\"kind\":\"object\",\"item\":\"\",\"fields\":{\"id\":\"string\",\"tag\":\"string\"},\"explode\":true,\"required\":true},{\"name\":\"id\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"int64\",\"fields\":{},\"explode\":true,\"required\":true}],\"after\":[{\"name\":\"ids\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"int64\",\"fields\":{},\"explode\":false,\"required\":false}],\"witnesses\":[{}]}", al.Conflict},
		{w126GraphInput, "{\"schema\":{\"kind\":\"object\",\"nullable\":false,\"fields\":{\"id\":{\"type\":{\"kind\":\"scalar\",\"nullable\":false,\"scalar\":\"ID\"}},\"items\":{\"type\":{\"kind\":\"list\",\"nullable\":false,\"element\":{\"kind\":\"scalar\",\"nullable\":false,\"scalar\":\"Int\"}}},\"mode\":{\"type\":{\"kind\":\"enum\",\"nullable\":false,\"values\":[\"fast\",\"slow\"]},\"default\":\"fast\"},\"optional\":{\"type\":{\"kind\":\"scalar\",\"nullable\":true,\"scalar\":\"String\"}},\"explicit\":{\"type\":{\"kind\":\"scalar\",\"nullable\":true,\"scalar\":\"String\"}}}},\"values\":{\"id\":1,\"items\":2147483648}}", al.Invalid},
		{w126GraphInput, "{\"schema\":{\"kind\":\"object\",\"nullable\":false,\"fields\":{\"id\":{\"type\":{\"kind\":\"scalar\",\"nullable\":false,\"scalar\":\"ID\"}},\"items\":{\"type\":{\"kind\":\"list\",\"nullable\":false,\"element\":{\"kind\":\"scalar\",\"nullable\":false,\"scalar\":\"Int\"}}},\"mode\":{\"type\":{\"kind\":\"enum\",\"nullable\":false,\"values\":[\"fast\",\"slow\"]},\"default\":\"fast\"},\"optional\":{\"type\":{\"kind\":\"scalar\",\"nullable\":true,\"scalar\":\"String\"}},\"explicit\":{\"type\":{\"kind\":\"scalar\",\"nullable\":true,\"scalar\":\"String\"}}}},\"values\":{\"id\":1,\"items\":2,\"mode\":null}}", al.Invalid},
		{w126GraphNull, "{\"declarations\":[{\"path\":[\"data\"],\"nullable\":true},{\"path\":[\"data\",\"items\"],\"nullable\":false},{\"path\":[\"data\",\"items\",0],\"nullable\":false},{\"path\":[\"data\",\"items\",0,\"name\"],\"nullable\":false},{\"path\":[\"other\"],\"nullable\":true}],\"error_paths\":[[\"other\"]],\"envelope\":{\"data\":null}}", al.Invalid},
		{w126EncodeQuery, "{\"rules\":[{\"name\":\"a\",\"style\":\"form\",\"kind\":\"array\",\"item\":\"int64\",\"fields\":{},\"explode\":false,\"required\":true}],\"values\":{\"a\":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36,37,38,39,40,41,42,43,44,45,46,47,48,49,50,51,52,53,54,55,56,57,58,59,60,61,62,63,64]}}", al.Limit},
		{w126EncodePath, "{\"rule\":{\"name\":\"a\",\"style\":\"simple\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":true},\"input\":{\"value\":[\"/outside\"]}}", al.Invalid},
		{w126EncodeHeader, "{\"rule\":{\"name\":\"h\",\"style\":\"simple\",\"kind\":\"array\",\"item\":\"string\",\"fields\":{},\"explode\":false,\"required\":true},\"input\":{\"value\":[\"bad/value\"]}}", al.Invalid},
		{w126GraphInput, "{\"schema\":{\"kind\":\"object\",\"nullable\":false,\"fields\":{\"x\":{\"type\":{\"kind\":\"scalar\",\"nullable\":false,\"scalar\":\"Int\"},\"default\":\"7\"}}},\"values\":{\"x\":7}}", al.Invalid},
		{w126GraphNull, "{\"declarations\":[{\"path\":[],\"nullable\":true},{\"path\":[\"a\",\"b\"],\"nullable\":false}],\"error_paths\":[[\"a\",\"b\"]],\"envelope\":{\"data\":null}}", al.Invalid},
	} {
		x, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		v, e := c.fn(t.Context(), x.(al.Inputs))
		if v != nil || !al.Is(e, c.code) {
			t.Fatalf("refusal got %v %v want %s input %s", v, e, c.code, c.raw)
		}
	}
}

func TestAPIWireWave126ExactWireAndHeaderBoundaries(t *testing.T) {
	rule := func(n string) al.Inputs {
		return al.Inputs{"name": n, "style": "form", "kind": "array", "item": "string", "fields": al.Inputs{}, "explode": false, "required": true}
	}
	rules := []any{rule("a"), rule("b")}
	a, b := make([]any, 64), make([]any, 22)
	for j := range a {
		a[j] = strings.Repeat(" ", 256)
	}
	for j := 0; j < 21; j++ {
		b[j] = strings.Repeat(" ", 256)
	}
	b[21] = strings.Repeat(" ", 55) + "xx"
	v := al.Inputs{"a": a, "b": b}
	// Independent construction: comma is literal; each space occupies 3 bytes.
	token := strings.Repeat("%20", 256)
	p := strings.Repeat(token+",", 63) + token
	q := strings.Repeat(token+",", 21) + strings.Repeat("%20", 55) + "xx"
	expected := "a=" + p + "&b=" + q
	if len(expected) != 65536 {
		t.Fatal(len(expected))
	}
	got, e := w126EncodeQuery(t.Context(), al.Inputs{"rules": rules, "values": v})
	if e != nil || got.(al.Inputs)["wire"] != expected {
		t.Fatalf("exact wire refused or changed: %v", e)
	}
	bound, e := w126BindQuery(t.Context(), al.Inputs{"rules": rules, "wire": expected})
	if e != nil {
		t.Fatal(e)
	}
	actual, _ := json.Marshal(bound)
	want, _ := json.Marshal(al.Inputs{"values": v})
	if !bytes.Equal(actual, want) {
		t.Fatal("exact cap roundtrip mismatch")
	}
	b[21] = b[21].(string) + "x"
	if got, e := w126EncodeQuery(t.Context(), al.Inputs{"rules": rules, "values": v}); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("65537 encoder: %v", e)
	}
	if got, e := w126BindQuery(t.Context(), al.Inputs{"rules": rules, "wire": expected + "x"}); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("65537 binder: %v", e)
	}
	for _, prefix := range []string{"$request.header.", "$response.header."} {
		exchange := al.Inputs{"request": al.Inputs{"header": al.Inputs{}}, "response": al.Inputs{"header": al.Inputs{}}}
		got, e := w126Expression(t.Context(), al.Inputs{"exchange": exchange, "expression": prefix + strings.Repeat("a", 256)})
		if e != nil {
			t.Fatal(e)
		}
		actual, _ := json.Marshal(got)
		if string(actual) != "{\"found\":false,\"value\":null}" {
			t.Fatal(string(actual))
		}
		if got, e := w126Expression(t.Context(), al.Inputs{"exchange": exchange, "expression": prefix + strings.Repeat("a", 257)}); got != nil || !al.Is(e, al.Limit) {
			t.Fatalf("257 header name: %v %v", got, e)
		}
	}
}
