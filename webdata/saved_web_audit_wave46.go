package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
	"sort"
	"strings"
)

func registerWebAuditWave46(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_cors_exposed_header_coverage", al.Ports{"text": al.String}, al.Records, corsExposureWave46},
		{"api.project_saved_graphql_error_extension_codes", al.Ports{"text": al.String}, al.Records, errorCodesWave46},
		{"api.audit_saved_jsonapi_member_collisions", al.Ports{"text": al.String}, al.Records, memberCollisionsWave46},
		{"openapi.audit_named_required_property_declarations", al.Ports{"text": al.String, "name": al.String}, al.Records, requiredDeclarationsWave46},
		{"html.audit_authored_accesskey_conflicts", al.Ports{"html": al.String}, al.Records, accesskeyConflictsWave46},
		{"xml.audit_selected_leaf_text_uniqueness", al.Ports{"text": al.String, "name": al.Object}, al.Records, leafUniquenessWave46},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Only literal saved explicit exposure names, not HTTP/browser visibility semantics.
func corsExposureWave46(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	rows, ok := m["headers"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	names := map[string]int64{}
	tokens := []string{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, nok := row["name"].(string)
		value, vok := row["value"].(string)
		if !nok || !vok || !headerNameWave44(name) || name[0] == ':' || len(value) > 8192 || !cleanTextWave43(strings.ReplaceAll(value, "\t", " ")) {
			return nil, al.Reject(al.Invalid)
		}
		name = strings.ToLower(name)
		names[name]++
		if name != "access-control-expose-headers" {
			continue
		}
		for _, p := range strings.Split(value, ",") {
			t := strings.Trim(p, " \t")
			if !headerNameWave44(t) || t[0] == ':' {
				return nil, al.Reject(al.Invalid)
			}
			if len(tokens) == 256 {
				return nil, al.Reject(al.Limit)
			}
			tokens = append(tokens, strings.ToLower(t))
		}
	}
	out := []any{}
	seen := map[string]bool{}
	for i, t := range tokens {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var occurrences any = names[t]
		if t == "*" {
			occurrences = nil
		}
		safe := false
		switch t {
		case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
			safe = true
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "token": t, "wildcard_literal": t == "*", "field_occurrences": occurrences, "repeated_token": seen[t], "cors_safelisted_name": safe, "forbidden_response_name": t == "set-cookie" || t == "set-cookie2"})
		seen[t] = true
	}
	return out, nil
}

func errorCodesWave46(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	rows, ok := m["errors"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	counts := map[string]int64{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		ext, has := row["extensions"]
		var code any
		ord := int64(i + 1)
		var count int64
		if has {
			obj, ok := ext.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if c, has := obj["code"]; has {
				s, ok := c.(string)
				if !ok || s == "" || len(s) > 128 || !cleanTextWave43(s) {
					return nil, al.Reject(al.Invalid)
				}
				code = s
				counts[s]++
				count = counts[s]
			}
		}
		out = append(out, al.Inputs{"ordinal": ord, "extensions_present": has, "code": code, "code_occurrence": count})
	}
	return out, nil
}

func memberCollisionsWave46(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	r, ok := m["data"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	attrs, rels := al.Inputs{}, al.Inputs{}
	for _, k := range []string{"attributes", "relationships"} {
		if v, has := r[k]; has {
			obj, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if k == "attributes" {
				attrs = obj
			} else {
				rels = obj
			}
		}
	}
	if len(attrs)+len(rels) > 256 {
		return nil, al.Reject(al.Limit)
	}
	keys := map[string]bool{}
	for _, obj := range []al.Inputs{attrs, rels} {
		for k := range obj {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if k == "" || len(k) > 128 || !cleanTextWave43(k) {
				return nil, al.Reject(al.Invalid)
			}
			keys[k] = true
		}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	out := []any{}
	for _, k := range sorted {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		_, a := attrs[k]
		_, b := rels[k]
		reserved := k == "type" || k == "id"
		if a && b || reserved {
			out = append(out, al.Inputs{"member": k, "attribute": a, "relationship": b, "reserved_type_or_id": reserved})
		}
	}
	return out, nil
}

func requiredDeclarationsWave46(ctx context.Context, in al.Inputs) (any, error) {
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
	props := al.Inputs{}
	if v, has := r["properties"]; has {
		props, ok = v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	required := []any{}
	if v, has := r["required"]; has {
		required, ok = v.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	if len(props)+len(required) > 256 {
		return nil, al.Reject(al.Limit)
	}
	for k := range props {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "" || len(k) > 128 || !cleanTextWave43(k) {
			return nil, al.Reject(al.Invalid)
		}
	}
	out := []any{}
	seen := map[string]bool{}
	for i, v := range required {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, ok := v.(string)
		if !ok || k == "" || len(k) > 128 || !cleanTextWave43(k) || seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		_, declared := props[k]
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "member": k, "locally_declared": declared})
	}
	return out, nil
}

func accesskeyConflictsWave46(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	by := map[string][]any{}
	var ordinal, total int64
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		a := selectAttrs(n)
		raw, has := a["accesskey"]
		if !has {
			return true, nil
		}
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(" \t\n\r\f", r) }) {
			if len(part) != 1 || part[0] < 33 || part[0] > 126 {
				return false, al.Reject(al.Invalid)
			}
			key := strings.ToLower(part)
			if seen[key] {
				return false, al.Reject(al.Invalid)
			}
			seen[key] = true
			if total == 256 {
				return false, al.Reject(al.Limit)
			}
			total++
			by[key] = append(by[key], ordinal)
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(by[k]) > 1 {
			out = append(out, al.Inputs{"key": k, "element_ordinals": by[k], "element_count": int64(len(by[k]))})
		}
	}
	return out, nil
}

func leafUniquenessWave46(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	name, e := xmlQueryName(in["name"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	pending := []*xn{root}
	out := []any{}
	var ordinal int64
	first := map[string]int64{}
	counts := map[string]int64{}
	for len(pending) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		ordinal++
		if n.name == name {
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			if len(n.kids) != 0 {
				return nil, al.Reject(al.Invalid)
			}
			key := n.text.String()
			if len(key) > 4096 || strings.ContainsRune(key, '\uFFFD') {
				return nil, al.Reject(al.Invalid)
			}
			if counts[key] == 0 {
				first[key] = ordinal
			}
			counts[key]++
			out = append(out, al.Inputs{"element_ordinal": ordinal, "first_element_ordinal": first[key], "occurrence": counts[key]})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
