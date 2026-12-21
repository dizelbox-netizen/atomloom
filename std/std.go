// Package std supplies explicitly registered, deterministic data operations.
package std

import (
	"cmp"
	"context"
	"reflect"
	"sort"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type handler func(al.Inputs) (any, error)

func add(r *al.Registry, name string, ports al.Ports, out al.Kind, fn handler) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports, Output: out, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return fn(i) }})
}

func Registry() *al.Registry {
	r := new(al.Registry)
	if err := Register(r); err != nil {
		panic(err)
	}
	return r
}

func Register(r *al.Registry) error {
	if e := transforms(r); e != nil {
		return e
	}
	if e := dataOps(r); e != nil {
		return e
	}
	if e := logic(r); e != nil {
		return e
	}
	for _, x := range []struct {
		name string
		p    al.Ports
		k    al.Kind
		run  handler
	}{
		{"text.trim", al.Ports{"text": al.String}, al.String, func(i al.Inputs) (any, error) { return strings.TrimSpace(i["text"].(string)), nil }},
		{"text.contains", al.Ports{"text": al.String, "part": al.String}, al.Bool, func(i al.Inputs) (any, error) { return strings.Contains(i["text"].(string), i["part"].(string)), nil }},
		{"json.decode", al.Ports{"text": al.String}, al.Object, func(i al.Inputs) (any, error) { return al.Decode([]byte(i["text"].(string))) }},
		{"records.count", al.Ports{"rows": al.Records}, al.Int, func(i al.Inputs) (any, error) { return int64(len(rows(i))), nil }},
		{"records.where_equal", al.Ports{"rows": al.Records, "field": al.String, "equals": al.String}, al.Records, where},
		{"records.difference_by", al.Ports{"rows": al.Records, "exclude": al.Records, "key": al.String}, al.Records, difference},
		{"records.unique_by", al.Ports{"rows": al.Records, "key": al.String, "policy": al.String}, al.Records, unique},
		{"records.group_count", al.Ports{"rows": al.Records, "key": al.String}, al.Object, group},
		{"records.sort_by", al.Ports{"rows": al.Records, "key": al.String}, al.Records, sortBy},
	} {
		if e := add(r, x.name, x.p, x.k, x.run); e != nil {
			return e
		}
	}
	return nil
}

func rows(i al.Inputs) []any { return i["rows"].([]any) }
func bad() (any, error)      { return nil, al.Reject(al.Invalid) }
func where(i al.Inputs) (any, error) {
	out := []any{}
	for _, row := range rows(i) {
		v, ok := row.(al.Inputs)[i["field"].(string)].(string)
		if !ok {
			return bad()
		}
		if v == i["equals"] {
			out = append(out, row)
		}
	}
	return out, nil
}

func keys(a []any, k string) ([]any, error) {
	out := make([]any, len(a))
	var kind al.Kind
	for j, x := range a {
		v := x.(al.Inputs)[k]
		n := al.KindOf(v)
		if n != al.Int && n != al.String || kind != "" && kind != n {
			return nil, al.Reject(al.Invalid)
		}
		kind = n
		out[j] = v
	}
	return out, nil
}

func index(a []any, k string, policy string) (map[any]int, error) {
	if policy != "first" && policy != "last" && policy != "error" {
		return nil, al.Reject(al.Invalid)
	}
	xs, e := keys(a, k)
	if e != nil {
		return nil, e
	}
	idx := map[any]int{}
	for j, v := range xs {
		if _, dup := idx[v]; dup {
			if policy == "error" {
				return nil, al.Reject(al.Conflict)
			}
			if policy == "first" {
				continue
			}
		}
		idx[v] = j
	}
	return idx, nil
}

func difference(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	b := i["exclude"].([]any)
	seen, e := index(b, k, "error")
	if e != nil {
		return nil, e
	}
	if _, e = index(a, k, "error"); e != nil {
		return nil, e
	}
	if len(a) > 0 && len(b) > 0 && reflect.TypeOf(a[0].(al.Inputs)[k]) != reflect.TypeOf(b[0].(al.Inputs)[k]) {
		return bad()
	}
	out := []any{}
	for _, x := range a {
		if _, ok := seen[x.(al.Inputs)[k]]; !ok {
			out = append(out, x)
		}
	}
	return out, nil
}

func unique(i al.Inputs) (any, error) {
	k := i["key"].(string)
	idx, e := index(rows(i), k, i["policy"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, x := range rows(i) {
		if idx[x.(al.Inputs)[k]] == j {
			out = append(out, x)
		}
	}
	return out, nil
}

func group(i al.Inputs) (any, error) {
	counts := map[string]int64{}
	for _, x := range rows(i) {
		k, ok := x.(al.Inputs)[i["key"].(string)].(string)
		if !ok {
			return bad()
		}
		counts[k]++
	}
	return counts, nil
}

func sortBy(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	if _, e := keys(a, k); e != nil {
		return nil, e
	}
	sort.SliceStable(a, func(x, y int) bool {
		l, r := a[x].(al.Inputs)[k], a[y].(al.Inputs)[k]
		if s, ok := l.(string); ok {
			return cmp.Less(s, r.(string))
		}
		return l.(int64) < r.(int64)
	})
	return a, nil
}
