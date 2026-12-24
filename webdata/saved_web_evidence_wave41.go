package webdata

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerWebEvidenceWave41(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.audit_saved_graphql_error_data_paths", al.Ports{"text": al.String}, al.Records, auditErrorDataPathsWave41},
		{"api.project_saved_graphql_field_type_inventory", al.Ports{"text": al.String}, al.Records, projectFieldTypesWave41},
		{"html.project_authored_aria_live_regions", al.Ports{"html": al.String}, al.Records, projectAriaLiveWave41},
		{"openapi.project_named_object_cardinality", al.Ports{"text": al.String, "name": al.String}, al.Object, projectObjectCardinalityWave41},
		{"http.compare_saved_content_disposition_metadata", al.Ports{"before": al.Array, "after": al.Array}, al.Object, compareDispositionWave41},
		{"xml.project_selected_leaf_decimal_parts", al.Ports{"text": al.String, "name": al.Object}, al.Records, projectDecimalLeavesWave41},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func cleanTextWave41(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func gqlNameWave41(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func jsonObjectWave41(ctx context.Context, in al.Inputs) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s := in["text"].(string)
	if len(s) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(s))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func auditErrorDataPathsWave41(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave41(ctx, in)
	if e != nil {
		return nil, e
	}
	data, hasData := m["data"]
	if hasData && data != nil {
		if _, ok := data.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	out := []any{}
	raw, has := m["errors"]
	if !has {
		return out, nil
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if s, ok := r["message"].(string); !ok || s == "" {
			return nil, al.Reject(al.Invalid)
		}
		var depth int64
		state := "path_absent"
		if raw, has := r["path"]; has {
			path, ok := raw.([]any)
			if !ok || len(path) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if len(path) > 64 {
				return nil, al.Reject(al.Limit)
			}
			for _, token := range path {
				switch x := token.(type) {
				case string:
					if !gqlNameWave41(x) {
						return nil, al.Reject(al.Invalid)
					}
				case int64:
					if x < 0 {
						return nil, al.Reject(al.Invalid)
					}
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
			cur := data
			state = "data_absent"
			if hasData {
				state = "resolved"
				for _, token := range path {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					if cur == nil {
						state = "null_ancestor"
						break
					}
					switch x := token.(type) {
					case string:
						ob, ok := cur.(al.Inputs)
						if !ok {
							state = "container_mismatch"
							break
						}
						var has bool
						cur, has = ob[x]
						if !has {
							state = "missing"
							break
						}
					case int64:
						a, ok := cur.([]any)
						if !ok {
							state = "container_mismatch"
							break
						}
						if x >= int64(len(a)) {
							state = "missing"
							break
						}
						cur = a[x]
					}
					if state != "resolved" {
						break
					}
					depth++
				}
				if state == "resolved" && cur == nil {
					state = "resolved_null"
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "state": state, "matched_segments": depth})
	}
	return out, nil
}
func projectFieldTypesWave41(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave41(ctx, in)
	if e != nil {
		return nil, e
	}
	if m["kind"] != "OBJECT" && m["kind"] != "INTERFACE" {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["fields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := r["name"].(string)
		if !ok || !gqlNameWave41(n) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[n] {
			return nil, al.Reject(al.Conflict)
		}
		seen[n] = true
		t, ok := r["type"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		wrappers := []any{}
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k, ok := t["kind"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(t) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			rawName, hasName := t["name"]
			next, hasNext := t["ofType"]
			if !hasName || !hasNext {
				return nil, al.Reject(al.Invalid)
			}
			if k == "LIST" || k == "NON_NULL" {
				if len(wrappers) == 16 {
					return nil, al.Reject(al.Limit)
				}
				if rawName != nil || k == "NON_NULL" && len(wrappers) > 0 && wrappers[len(wrappers)-1] == "NON_NULL" {
					return nil, al.Reject(al.Invalid)
				}
				wrappers = append(wrappers, k)
				child, ok := next.(al.Inputs)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				t = child
				continue
			}
			switch k {
			case "SCALAR", "OBJECT", "INTERFACE", "UNION", "ENUM":
			default:
				return nil, al.Reject(al.Invalid)
			}
			name, ok := rawName.(string)
			if !ok || !gqlNameWave41(name) || next != nil {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, al.Inputs{"ordinal": int64(i + 1), "field": n, "wrappers": wrappers, "terminal_kind": k, "terminal_name": name})
			break
		}
	}
	return out, nil
}
func projectAriaLiveWave41(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		ordinal++
		a := selectAttrs(n)
		live, has := a["aria-live"]
		if !has {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		if live != "off" && live != "polite" && live != "assertive" {
			return false, al.Reject(al.Invalid)
		}
		row := al.Inputs{"element_ordinal": ordinal, "live": live, "atomic": nil, "busy": nil, "relevant": nil}
		for _, k := range []string{"atomic", "busy"} {
			if v, has := a["aria-"+k]; has {
				if v != "true" && v != "false" {
					return false, al.Reject(al.Invalid)
				}
				row[k] = v == "true"
			}
		}
		if raw, has := a["aria-relevant"]; has {
			if len(raw) > 128 {
				return false, al.Reject(al.Limit)
			}
			vals := strings.Fields(raw)
			if len(vals) == 0 {
				return false, al.Reject(al.Invalid)
			}
			tokens := []any{}
			seen := map[string]bool{}
			for _, v := range vals {
				switch v {
				case "additions", "removals", "text", "all":
				default:
					return false, al.Reject(al.Invalid)
				}
				if seen[v] {
					return false, al.Reject(al.Conflict)
				}
				seen[v] = true
				tokens = append(tokens, v)
			}
			if seen["all"] && len(tokens) != 1 {
				return false, al.Reject(al.Invalid)
			}
			row["relevant"] = tokens
		}
		out = append(out, row)
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectObjectCardinalityWave41(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave41(ctx, in)
	if e != nil {
		return nil, e
	}
	version, ok := m["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
		return nil, al.Reject(al.Version)
	}
	c, ok := m["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := c["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	name := in["name"].(string)
	if name == "" || len(name) > 128 || !cleanTextWave41(name) {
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
	out := al.Inputs{"min_properties": int64(0), "max_properties": nil}
	for k, v := range map[string]string{"minProperties": "min_properties", "maxProperties": "max_properties"} {
		if raw, has := r[k]; has {
			n, ok := raw.(int64)
			if !ok || n < 0 {
				return nil, al.Reject(al.Invalid)
			}
			out[v] = n
		}
	}
	if max, has := out["max_properties"].(int64); has && max < out["min_properties"].(int64) {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}
func compareDispositionWave41(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, e := decodeSavedContentDisposition(in["before"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := decodeSavedContentDisposition(in["after"].([]any))
	if e != nil {
		return nil, e
	}
	x, y := a.(al.Inputs), b.(al.Inputs)
	var sameName, sameSource any
	if x["filename"] != nil && y["filename"] != nil {
		sameName = x["filename"] == y["filename"]
		sameSource = x["filename_source"] == y["filename_source"]
	}
	return al.Inputs{"same_disposition": x["disposition"] == y["disposition"], "before_name_present": x["filename"] != nil, "after_name_present": y["filename"] != nil, "same_filename": sameName, "same_filename_source": sameSource}, nil
}
func projectDecimalLeavesWave41(ctx context.Context, in al.Inputs) (any, error) {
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
			s := strings.Trim(n.text.String(), " \r\n\t")
			if len(n.kids) != 0 || s == "" || len(s) > 258 {
				return nil, al.Reject(al.Invalid)
			}
			t, negative := strings.CutPrefix(s, "-")
			whole, fraction, point := strings.Cut(t, ".")
			if whole == "" || len(whole) > 1 && whole[0] == '0' || point && fraction == "" || len(whole)+len(fraction) > 256 {
				return nil, al.Reject(al.Invalid)
			}
			digits := whole + fraction
			for i := range len(digits) {
				if digits[i] < '0' || digits[i] > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			coefficient := strings.TrimLeft(digits, "0")
			if coefficient == "" {
				coefficient = "0"
			} else if negative {
				coefficient = "-" + coefficient
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "coefficient": coefficient, "scale": int64(len(fraction))})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
