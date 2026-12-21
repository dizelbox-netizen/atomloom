package main

import (
	"context"
	"reflect"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func register(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(al.Inputs) (any, error)
	}{
		{"check", al.Ports{"item": al.Object}, al.Bool, func(i al.Inputs) (any, error) {
			if i["item"].(al.Inputs)["valid"] != true {
				return nil, al.Reject(al.Invalid)
			}
			return true, nil
		}},
		{"errors", al.Ports{"rows": al.Records}, al.Array, func(i al.Inputs) (any, error) {
			ids := []any{}
			for _, v := range i["rows"].([]any) {
				x := v.(al.Inputs)
				if x["error"] != nil {
					ids = append(ids, x["id"])
				}
			}
			return ids, nil
		}},
		{"eligible", al.Ports{"rows": al.Records, "decisions": al.Records}, al.Records, eligible},
		{"review", al.Ports{"item": al.Object}, al.String, review},
		{"draft", al.Ports{"rows": al.Records}, al.String, draft},
		{"compare", al.Ports{"offers": al.Records, "adults": al.Int, "children": al.Int, "bags": al.Int, "direct": al.Bool, "currency": al.String, "limit": al.Int}, al.Object, compare},
		{"recheck", al.Ports{"quote": al.Object, "current": al.Object}, al.Object, func(i al.Inputs) (any, error) {
			if !reflect.DeepEqual(i["current"], i["quote"]) || !validOffer(i["current"].(al.Inputs)) {
				return nil, al.Reject(al.Conflict)
			}
			return i["current"], nil
		}},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: "sample." + v.name, Version: "1.0.0", Inputs: v.ports, Output: v.kind, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return v.fn(i) }}); e != nil {
			return e
		}
	}
	if err := r.Register(al.Func{Descriptor: al.Spec{
		Name: "sample.approve", Version: "1.0.0", Inputs: al.Ports{"item": al.Object},
		Output: al.Bool, Effect: al.External, Capabilities: []string{"requests.approve"},
	}, Apply: func(context.Context, al.Inputs) (any, error) { return nil, al.Reject(al.Denied) }}); err != nil {
		return err
	}
	for _, n := range []string{"book", "pay", "issue"} {
		k := al.Object
		if n == "issue" {
			k = al.Array
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: "sample." + n, Version: "1.0.0", Inputs: al.Ports{"quote": al.Object}, Output: k, Effect: al.External, Capabilities: []string{"trip." + n}}, Apply: func(context.Context, al.Inputs) (any, error) { return nil, al.Reject(al.Denied) }}); e != nil {
			return e
		}
	}
	return nil
}

func review(i al.Inputs) (any, error) {
	x := i["item"].(al.Inputs)
	amount, ok := x["minor"].(int64)
	if !ok || amount < 0 || x["resource"] != "office" || len(x) != 3 {
		return al.Deny, nil
	}
	rule := al.Rule{ID: "office", Version: "1.0.0", Host: "local", Subject: "team", Atom: "request", Resource: "office", Org: "demo", Recipient: "supplies", Maximum: 50, Currency: "USD", Until: time.Unix(200, 0)}
	req := al.Request{Identity: al.Identity{Host: "local", Subject: "team"}, Atom: "request", Terms: al.Terms{Org: "demo", Recipient: "supplies", Currency: "USD", Minor: amount, Resource: "office"}}
	if rule.Match(req, time.Unix(100, 0)) {
		return al.Allow, nil
	}
	return al.Ask, nil
}

func draft(i al.Inputs) (any, error) {
	var ids []string
	for _, v := range i["rows"].([]any) {
		x := v.(al.Inputs)
		if x["value"] == "ask" {
			ids = append(ids, x["id"].(string))
		}
	}
	return "Review request " + strings.Join(ids, ", "), nil
}

func validOffer(q al.Inputs) bool {
	price, ok := q["minor"].(int64)
	id, _ := q["offer"].(string)
	return ok && price > 0 && price <= 15000000 && id != "" && q["currency"] == "RUB" && q["adults"] == int64(2) && q["children"] == int64(1) && q["direct"] == true && q["bags"] == int64(3) && q["available"] == true
}

func compare(i al.Inputs) (any, error) {
	var best al.Inputs
	for _, v := range i["offers"].([]any) {
		q := v.(al.Inputs)
		if !validOffer(q) || q["minor"].(int64) > i["limit"].(int64) {
			continue
		}
		match := true
		for _, k := range []string{"adults", "children", "direct", "bags", "currency"} {
			if q[k] != i[k] {
				match = false
			}
		}
		if match && (best == nil || q["minor"].(int64) < best["minor"].(int64)) {
			best = q
		}
	}
	if best == nil {
		return nil, al.Reject(al.Unavailable)
	}
	return best, nil
}

func eligible(i al.Inputs) (any, error) {
	rows, decisions := i["rows"].([]any), i["decisions"].([]any)
	if len(rows) != len(decisions) {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for j, d := range decisions {
		decision := d.(al.Inputs)
		if decision["id"] != rows[j].(al.Inputs)["id"] {
			return nil, al.Reject(al.Invalid)
		}
		if decision["value"] == "allow" {
			out = append(out, rows[j])
		}
	}
	return out, nil
}
