package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
	"strings"
)

func registerWebAuditWave47(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_set_cookie_name_repetitions", al.Ports{"text": al.String}, al.Records, cookieNamesWave47},
		{"api.audit_saved_graphql_error_location_bounds", al.Ports{"text": al.String}, al.Records, errorLocationsWave47},
		{"html.audit_authored_script_attribute_conflicts", al.Ports{"html": al.String}, al.Records, scriptConflictsWave47},
		{"openapi.audit_named_example_required_coverage", al.Ports{"text": al.String, "name": al.String}, al.Records, exampleCoverageWave47},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Cookie names are compared case-sensitively and neither names nor values are returned.
func cookieNamesWave47(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(m) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["set_cookie"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	first := map[string]int64{}
	counts := map[string]int64{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || len(s) > 8192 || !cleanTextWave43(strings.ReplaceAll(s, "\t", " ")) {
			return nil, al.Reject(al.Invalid)
		}
		pair, _, _ := strings.Cut(s, ";")
		raw, _, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		key := strings.Trim(raw, " \t")
		if !headerNameWave44(key) || key[0] == ':' {
			return nil, al.Reject(al.Invalid)
		}
		ord := int64(i + 1)
		if counts[key] == 0 {
			first[key] = ord
		}
		counts[key]++
		out = append(out, al.Inputs{"ordinal": ord, "first_name_ordinal": first[key], "name_occurrence": counts[key]})
	}
	return out, nil
}

// Compare reported one-based coordinates with caller-declared maximum columns;
// no GraphQL parsing or character-unit inference.
func errorLocationsWave47(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(m) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	errors, ok := m["errors"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	maxima, ok := m["max_columns"].([]any)
	if !ok || len(maxima) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(maxima) > 4096 || len(errors) > 256 {
		return nil, al.Reject(al.Limit)
	}
	limits := make([]int64, len(maxima))
	for i, v := range maxima {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, ok := v.(int64)
		if !ok || x < 1 || x > 1<<20 {
			return nil, al.Reject(al.Invalid)
		}
		limits[i] = x
	}
	out := []any{}
	for i, v := range errors {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		loc, has := row["locations"]
		if !has {
			continue
		}
		ls, ok := loc.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		for j, raw := range ls {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			p, ok := raw.(al.Inputs)
			if !ok || len(p) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			line, a := p["line"].(int64)
			col, b := p["column"].(int64)
			if !a || !b || line < 1 || col < 1 {
				return nil, al.Reject(al.Invalid)
			}
			state := "within_supplied_bounds"
			if line > int64(len(limits)) {
				state = "line_outside"
			} else if col > limits[line-1] {
				state = "column_outside"
			}
			out = append(out, al.Inputs{"error_ordinal": int64(i + 1), "location_ordinal": int64(j + 1), "line": line, "column": col, "state": state})
		}
	}
	return out, nil
}

type scriptDeclWave47 struct {
	ord                        int64
	async, deferAttr, noModule bool
	typ                        string
	typePresent                bool
}

func scriptConflictsWave47(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	first := map[string]scriptDeclWave47{}
	out := []any{}
	var ordinal int64
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) && !htmlDocIs(n, "script") {
			return false, nil
		}
		if !htmlDocIs(n, "script") {
			return true, nil
		}
		a := selectAttrs(n)
		src, has := a["src"]
		if !has {
			return false, nil
		}
		if len(src) == 0 || len(src) > 8192 || !cleanTextWave43(src) {
			return false, al.Reject(al.Invalid)
		}
		if ordinal == 256 {
			return false, al.Reject(al.Limit)
		}
		ordinal++
		_, async := a["async"]
		_, deferAttr := a["defer"]
		_, noModule := a["nomodule"]
		typ, typePresent := a["type"]
		if len(typ) > 128 || !cleanTextWave43(typ) {
			return false, al.Reject(al.Invalid)
		}
		now := scriptDeclWave47{ordinal, async, deferAttr, noModule, typ, typePresent}
		old, seen := first[src]
		if !seen {
			first[src] = now
			return false, nil
		}
		diff := []any{}
		if old.async != now.async {
			diff = append(diff, "async")
		}
		if old.deferAttr != now.deferAttr {
			diff = append(diff, "defer")
		}
		if old.noModule != now.noModule {
			diff = append(diff, "nomodule")
		}
		if old.typ != now.typ || old.typePresent != now.typePresent {
			diff = append(diff, "type")
		}
		if len(diff) > 0 {
			out = append(out, al.Inputs{"script_ordinal": ordinal, "first_same_src_ordinal": old.ord, "different_authored_attributes": diff})
		}
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

// Only singular authored example versus literal required names at the named schema.
func exampleCoverageWave47(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	version, _ := m["openapi"].(string)
	if !openAPIDeclaredVersion(version) {
		return nil, al.Reject(al.Version)
	}
	comp, ok := m["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := comp["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	name := in["name"].(string)
	if name == "" || len(name) > 128 || !cleanTextWave43(name) {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := schemas[name].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if r["type"] != "object" {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := r["$ref"]; has {
		return nil, al.Reject(al.Invalid)
	}
	example, ok := r["example"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	req := []any{}
	if v, has := r["required"]; has {
		req, ok = v.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	if len(example)+len(req) > 256 {
		return nil, al.Reject(al.Limit)
	}
	for k := range example {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "" || len(k) > 128 || !cleanTextWave43(k) {
			return nil, al.Reject(al.Invalid)
		}
	}
	seen := map[string]bool{}
	out := []any{}
	for i, x := range req {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, ok := x.(string)
		if !ok || k == "" || len(k) > 128 || !cleanTextWave43(k) || seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		v, has := example[k]
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "member": k, "example_member_present": has, "example_member_null": has && v == nil})
	}
	return out, nil
}
