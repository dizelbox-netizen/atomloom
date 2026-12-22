package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestURLDataAtoms(t *testing.T) {
	r := new(al.Registry)
	if e := registerURLData(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(t *testing.T, op string, in al.Inputs, want any, code al.Code) {
		t.Helper()
		got, e := c.Invoke(context.Background(), "url."+op+"@1.0.0", in, al.Limits{})
		if code != "" {
			if got != nil || !al.Is(e, code) {
				t.Fatalf("%v %v; want %s", got, e, code)
			}
			return
		}
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%v %v; want %v", got, e, want)
		}
	}
	call(t, "parse_http", al.Inputs{"url": "HTTPS://Archive.example:0443/a%2Fb?term=a+b&term=c%2Bd#x%2Fy"}, al.Inputs{"scheme": "https", "host": "Archive.example", "port": "0443", "path": "/a%2Fb", "query": "term=a+b&term=c%2Bd", "fragment": "x%2Fy"}, "")
	call(t, "parse_http", al.Inputs{"url": "http://[2001:db8::1]:8080/"}, al.Inputs{"scheme": "http", "host": "2001:db8::1", "port": "8080", "path": "/", "query": "", "fragment": ""}, "")
	for _, raw := range []string{"//archive.example", "ftp://archive.example", "https:archive.example", "https:/only-path", "https://u:p@archive.example/", "https://archive.example:", "https://archive.example:0", "https://archive.example:65536", "https://[archive.example]/", "https://archive.example/a b", "https://archive.example/a\\b", "https://archive.example/?bad=%ZZ", "https://archive.example/%FF", "https://[2001:db8::1%25en0]/", "https://-host.example/", "https://host..example/"} {
		t.Run(raw, func(t *testing.T) { call(t, "parse_http", al.Inputs{"url": raw}, nil, al.Invalid) })
	}
	call(t, "parse_http", al.Inputs{"url": "https://a.example/" + strings.Repeat("a", urlDataMaxURL)}, nil, al.Limit)
	base := "https://archive.example/a/b/page?old=1"
	call(t, "resolve_http", al.Inputs{"base": base, "reference": "../c%2Fd?name=snow+day#spot"}, "https://archive.example/a/c%2Fd?name=snow+day#spot", "")
	call(t, "resolve_http", al.Inputs{"base": base, "reference": "//cdn.example/z"}, "https://cdn.example/z", "")
	call(t, "resolve_http", al.Inputs{"base": base, "reference": ""}, base, "")
	for _, raw := range []string{"file:///example", "https://person@else.example", "../%FF", "javascript:example"} {
		t.Run("ref_"+raw, func(t *testing.T) {
			call(t, "resolve_http", al.Inputs{"base": base, "reference": raw}, nil, al.Invalid)
		})
	}
	rows := []any{
		al.Inputs{"key": "q", "value": " snow day"},
		al.Inputs{"key": "q", "value": "C++"},
		al.Inputs{"key": "empty", "value": ""},
		al.Inputs{"key": "bare", "value": ""},
		al.Inputs{"key": "", "value": "雪"},
		al.Inputs{"key": "x", "value": "one&two=z"},
	}
	call(t, "query_pairs", al.Inputs{"query": "q=+snow+day&q=C%2B%2B&empty=&bare&=%E9%9B%AA&x=one%26two=z"}, rows, "")
	call(t, "encode_query_pairs", al.Inputs{"pairs": rows}, "q=+snow+day&q=C%2B%2B&empty=&bare=&=%E9%9B%AA&x=one%26two%3Dz", "")
	call(t, "query_pairs", al.Inputs{"query": ""}, []any{}, "")
	call(t, "encode_query_pairs", al.Inputs{"pairs": []any{}}, "", "")
	for _, raw := range []string{"a=%", "a=%FF", "a=1;b=2", "&a=1", "a=1&&b=2", "a=1&"} {
		t.Run("query_"+raw, func(t *testing.T) { call(t, "query_pairs", al.Inputs{"query": raw}, nil, al.Invalid) })
	}
	call(t, "query_pairs", al.Inputs{"query": "a=" + strings.Repeat("x", urlDataMaxField+1)}, nil, al.Limit)
	call(t, "query_pairs", al.Inputs{"query": strings.Repeat("a&", urlDataMaxPairs) + "b"}, nil, al.Limit)
	call(t, "query_pairs", al.Inputs{"query": strings.Repeat("x", urlDataMaxQuery+1)}, nil, al.Limit)
	call(t, "encode_query_pairs", al.Inputs{"pairs": []any{al.Inputs{"key": "a", "value": "b", "extra": true}}}, nil, al.Invalid)
	call(t, "encode_query_pairs", al.Inputs{"pairs": []any{al.Inputs{"key": "a", "value": int64(1)}}}, nil, al.Invalid)
	many := make([]any, 20)
	for i := range many {
		many[i] = al.Inputs{"key": "a", "value": strings.Repeat("?", urlDataMaxField)}
	}
	call(t, "encode_query_pairs", al.Inputs{"pairs": many}, nil, al.Limit)
}
