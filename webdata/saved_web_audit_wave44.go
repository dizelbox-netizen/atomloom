package webdata

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerWebAuditWave44(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.audit_saved_http2_header_order", al.Ports{"text": al.String}, al.Object, auditHTTP2OrderWave44},
		{"api.project_saved_graphql_interface_edges", al.Ports{"text": al.String}, al.Records, projectInterfacesWave44},
		{"api.project_saved_jsonapi_error_sources", al.Ports{"text": al.String}, al.Records, projectErrorSourcesWave44},
		{"openapi.project_named_string_constraints", al.Ports{"text": al.String, "name": al.String}, al.Object, projectStringConstraintsWave44},
		{"html.project_authored_aria_disabled_states", al.Ports{"html": al.String}, al.Records, projectDisabledWave44},
		{"xml.project_selected_leaf_booleans", al.Ports{"text": al.String, "name": al.Object}, al.Records, projectXMLBooleanWave44},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func headerNameWave44(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	if s[0] == ':' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))) {
			return false
		}
	}
	return true
}

// Saved field sequence only; no transport or full HTTP/2 conformance claim.
func auditHTTP2OrderWave44(ctx context.Context, in al.Inputs) (any, error) {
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
	var pseudo, regular int64
	after, dup, upper, unknown := []any{}, []any{}, []any{}, []any{}
	seen := map[string]bool{}
	request, response := false, false
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, nok := row["name"].(string)
		value, vok := row["value"].(string)
		if !nok || !vok || !headerNameWave44(n) || len(value) > 8192 || !cleanTextWave43(value) {
			return nil, al.Reject(al.Invalid)
		}
		o := int64(i + 1)
		lower := strings.ToLower(n)
		if lower != n {
			upper = append(upper, o)
		}
		if n[0] != ':' {
			regular++
			continue
		}
		pseudo++
		if regular > 0 {
			after = append(after, o)
		}
		if seen[lower] {
			dup = append(dup, o)
		}
		seen[lower] = true
		switch lower {
		case ":method", ":scheme", ":authority", ":path", ":protocol":
			request = true
		case ":status":
			response = true
		default:
			unknown = append(unknown, o)
		}
	}
	return al.Inputs{"pseudo_count": pseudo, "regular_count": regular, "pseudo_after_regular_ordinals": after, "duplicate_pseudo_ordinals": dup, "uppercase_name_ordinals": upper, "unknown_pseudo_ordinals": unknown, "mixed_request_response_pseudo": request && response}, nil
}
func projectInterfacesWave44(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	kind, _ := m["kind"].(string)
	owner, _ := m["name"].(string)
	if !(kind == "OBJECT" || kind == "INTERFACE") || !gqlNameWave43(owner) {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["interfaces"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, _ := row["name"].(string)
		if !gqlNameWave43(n) || n == owner {
			return nil, al.Reject(al.Invalid)
		}
		k, present := row["kind"]
		if present && k != "INTERFACE" {
			return nil, al.Reject(al.Invalid)
		}
		if seen[n] {
			return nil, al.Reject(al.Conflict)
		}
		seen[n] = true
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "implementer": owner, "interface": n, "kind_declared": present})
	}
	return out, nil
}
func pointerCountWave44(s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	if len(s) > 2048 || s[0] != '/' || !cleanTextWave43(s) {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '~' {
			if i+1 >= len(s) || s[i+1] != '0' && s[i+1] != '1' {
				return 0, false
			}
			i++
		}
	}
	return int64(strings.Count(s, "/")), true
}
func projectErrorSourcesWave44(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	if _, has := m["data"]; has {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["errors"].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		var status any
		if x, has := row["status"]; has {
			s, ok := x.(string)
			if !ok || len(s) != 3 || s[0] < '4' || s[0] > '5' || s[1] < '0' || s[1] > '9' || s[2] < '0' || s[2] > '9' {
				return nil, al.Reject(al.Invalid)
			}
			status = int64(s[0]-'0')*100 + int64(s[1]-'0')*10 + int64(s[2]-'0')
		}
		codePresent := false
		if x, has := row["code"]; has {
			s, ok := x.(string)
			if !ok || s == "" || len(s) > 256 || !cleanTextWave43(s) {
				return nil, al.Reject(al.Invalid)
			}
			codePresent = true
		}
		var pointer any
		parameter, header, sourcePresent := false, false, false
		if x, has := row["source"]; has {
			sourcePresent = true
			src, ok := x.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			for k, x := range src {
				s, ok := x.(string)
				if !ok || len(s) > 2048 || !cleanTextWave43(s) {
					return nil, al.Reject(al.Invalid)
				}
				switch k {
				case "pointer":
					count, ok := pointerCountWave44(s)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					pointer = count
				case "parameter":
					if s == "" {
						return nil, al.Reject(al.Invalid)
					}
					parameter = true
				case "header":
					if !headerNameWave44(s) || s[0] == ':' {
						return nil, al.Reject(al.Invalid)
					}
					header = true
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "status": status, "code_present": codePresent, "source_present": sourcePresent, "pointer_token_count": pointer, "parameter_present": parameter, "header_present": header})
	}
	return out, nil
}
func projectStringConstraintsWave44(ctx context.Context, in al.Inputs) (any, error) {
	m, e := jsonObjectWave43(ctx, in)
	if e != nil {
		return nil, e
	}
	version, ok := m["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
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
	if r["type"] != "string" {
		return nil, al.Reject(al.Invalid)
	}
	if _, has := r["$ref"]; has {
		return nil, al.Reject(al.Invalid)
	}
	var min, max any
	for _, key := range []string{"minLength", "maxLength"} {
		if x, has := r[key]; has {
			n, ok := x.(int64)
			if !ok || n < 0 {
				return nil, al.Reject(al.Invalid)
			}
			if key == "minLength" {
				min = n
			} else {
				max = n
			}
		}
	}
	if min != nil && max != nil && min.(int64) > max.(int64) {
		return nil, al.Reject(al.Invalid)
	}
	patternPresent, formatPresent := false, false
	for _, key := range []string{"pattern", "format"} {
		if x, has := r[key]; has {
			s, ok := x.(string)
			if !ok || len(s) > 4096 || !cleanTextWave43(s) || key == "format" && s == "" {
				return nil, al.Reject(al.Invalid)
			}
			if key == "pattern" {
				patternPresent = true
			} else {
				formatPresent = true
			}
		}
	}
	return al.Inputs{"min_length": min, "max_length": max, "pattern_declared": patternPresent, "format_declared": formatPresent}, nil
}
func projectDisabledWave44(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	var ordinal int64
	e = walkHTMLWave43(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		a := selectAttrs(n)
		raw, has := a["aria-disabled"]
		_, disabled := a["disabled"]
		if !has && !disabled {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		var aria any
		if has {
			if raw != "true" && raw != "false" {
				return false, al.Reject(al.Invalid)
			}
			aria = raw == "true"
		}
		support := false
		for _, tag := range []string{"button", "fieldset", "input", "optgroup", "option", "select", "textarea"} {
			if htmlDocIs(n, tag) {
				support = true
				break
			}
		}
		out = append(out, al.Inputs{"element_ordinal": ordinal, "aria_disabled": aria, "disabled_attribute": disabled, "native_tag_supports_disabled": support})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectXMLBooleanWave44(ctx context.Context, in al.Inputs) (any, error) {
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
			var v bool
			switch s {
			case "true", "1":
				v = true
			case "false", "0":
				v = false
			default:
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "value": v})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
