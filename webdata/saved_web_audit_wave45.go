package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
	"strings"
)

func registerWebAuditWave45(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_connection_option_coverage", al.Ports{"text": al.String}, al.Records, connectionCoverageWave45},
		{"api.project_saved_graphql_directive_argument_shapes", al.Ports{"text": al.String}, al.Records, directiveArgsWave45},
		{"api.project_saved_jsonapi_pagination_link_shapes", al.Ports{"text": al.String}, al.Records, paginationLinksWave45},
		{"openapi.project_named_numeric_bound_presence", al.Ports{"text": al.String, "name": al.String}, al.Object, numericBoundsWave45},
		{"html.project_authored_aria_pressed_states", al.Ports{"html": al.String}, al.Records, pressedStatesWave45},
		{"xml.project_selected_leaf_qname_shapes", al.Ports{"text": al.String, "name": al.Object}, al.Records, qnameShapesWave45},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

// Compare literal Connection tokens with names present in this saved sequence only.
func connectionCoverageWave45(ctx context.Context, in al.Inputs) (any, error) {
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
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, nok := row["name"].(string)
		value, vok := row["value"].(string)
		if !nok || !vok || !headerNameWave44(name) || name[0] == ':' || len(value) > 8192 || !cleanTextWave43(strings.ReplaceAll(value, "\t", " ")) {
			return nil, al.Reject(al.Invalid)
		}
		name = strings.ToLower(name)
		names[name]++
		if name != "connection" {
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
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "option": t, "field_occurrences": names[t], "repeated_option": seen[t]})
		seen[t] = true
	}
	return out, nil
}

func directiveArgsWave45(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	rows, ok := m["directives"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, _ := r["name"].(string)
		if !gqlNameWave43(name) || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		args, ok := r["args"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		local := map[string]bool{}
		for i, av := range args {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			a, ok := av.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			n, _ := a["name"].(string)
			if !gqlNameWave43(n) || local[n] {
				return nil, al.Reject(al.Invalid)
			}
			local[n] = true
			typ, ok := a["type"].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			kind, _ := typ["kind"].(string)
			switch kind {
			case "NON_NULL", "LIST", "SCALAR", "ENUM", "INPUT_OBJECT":
			default:
				return nil, al.Reject(al.Invalid)
			}
			def, present := a["defaultValue"]
			if def != nil {
				str, ok := def.(string)
				if !ok || len(str) > 4096 || !cleanTextWave43(str) {
					return nil, al.Reject(al.Invalid)
				}
			}
			out = append(out, al.Inputs{"directive": name, "argument": n, "argument_ordinal": int64(i + 1), "outer_kind": kind, "default_field_present": present, "default_non_null": def != nil})
		}
	}
	return out, nil
}

// Only the four standard pagination slots, without emitting or resolving targets.
func paginationLinksWave45(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	links, ok := m["links"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for _, key := range []string{"first", "last", "prev", "next"} {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, has := links[key]
		if !has {
			continue
		}
		shape := "null"
		meta := false
		if raw != nil {
			target, ok := raw.(string)
			if ok {
				shape = "string"
			} else {
				obj, ok := raw.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				target, ok = obj["href"].(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				shape = "object"
				if v, exists := obj["meta"]; exists {
					if _, ok := v.(al.Inputs); !ok {
						return nil, al.Reject(al.Invalid)
					}
					meta = true
				}
			}
			if target == "" || len(target) > 8192 || !cleanTextWave43(target) {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, al.Inputs{"slot": key, "shape": shape, "meta_present": meta})
	}
	return out, nil
}

// Deliberate exact-integer JSON subset of the number schema dialect.
func numericBoundsWave45(ctx context.Context, in al.Inputs) (any, error) {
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
	if r["type"] != "number" {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := r["$ref"]; has {
		return nil, al.Reject(al.Invalid)
	}
	result := al.Inputs{"dialect": version[:3]}
	for _, key := range []string{"minimum", "maximum", "multipleOf", "exclusiveMinimum", "exclusiveMaximum"} {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, has := r[key]
		if has {
			if strings.HasPrefix(key, "exclusive") && strings.HasPrefix(version, "3.0.") {
				if _, ok := v.(bool); !ok {
					return nil, al.Reject(al.Invalid)
				}
			} else {
				n, ok := v.(int64)
				if !ok || key == "multipleOf" && n <= 0 {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		result[key] = v
	}
	return result, nil
}

func pressedStatesWave45(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		a := selectAttrs(n)
		raw, has := a["aria-pressed"]
		if !has {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		switch raw {
		case "true", "false", "mixed", "undefined":
		default:
			return false, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"element_ordinal": ordinal, "declared_state": raw, "native_button_tag": htmlDocIs(n, "button"), "explicit_button_role": a["role"] == "button"})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func asciiNCNameWave45(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '.')) {
			return false
		}
	}
	return true
}
func qnameShapesWave45(ctx context.Context, in al.Inputs) (any, error) {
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
			s := strings.Trim(n.text.String(), " \t\r\n")
			prefix, local, has := strings.Cut(s, ":")
			if !has {
				local = prefix
				prefix = ""
			}
			if !asciiNCNameWave45(local) || has && !asciiNCNameWave45(prefix) {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "prefix": prefix, "local": local, "prefix_present": has})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
