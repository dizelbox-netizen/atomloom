package webdata

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedWebIntake(r *al.Registry) error {
	for _, s := range []struct {
		name   string
		ports  al.Ports
		output al.Kind
		apply  func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_selected_data_records", al.Ports{"html": al.String, "selector": al.String, "columns": al.Records}, al.Records, projectSavedDataRecords},
		{"xml.project_named_leaf_values", al.Ports{"text": al.String, "target": al.Object}, al.Records, projectSavedNamedLeaves},
		{"http.normalize_saved_deprecation_window", al.Ports{"deprecation": al.Array, "sunset": al.Array, "as_of": al.Int}, al.Object, normalizeSavedDeprecation},
		{"http.audit_saved_partial_content_window", al.Ports{"content_range": al.Array, "complete_length": al.Int, "start": al.Int, "end_exclusive": al.Int, "body_bytes": al.Int}, al.Object, auditSavedPartialWindow},
		{"openapi.bind_saved_scalar_path_inputs", al.Ports{"text": al.String, "method": al.String, "template": al.String, "saved_path": al.String}, al.Object, bindSavedScalarPath},
		{"openapi.project_declared_server_template_variables", al.Ports{"text": al.String}, al.Records, projectSavedServerVariables},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.output, Effect: al.Pure}, Apply: s.apply}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedDataRecords(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	src := in["html"].(string)
	if len(src) > 128<<10 {
		return nil, al.Reject(al.Limit)
	}
	cols := in["columns"].([]any)
	if len(cols) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(cols) > 16 {
		return nil, al.Reject(al.Limit)
	}
	mapped := map[string]string{}
	seen := map[string]bool{}
	attrs := []string{}
	for _, v := range cols {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		attr, aok := m["attribute"].(string)
		key, kok := m["output"].(string)
		if !aok || !kok || !strings.HasPrefix(attr, "data-") || len(attr) <= 5 || len(attr) > 64 || key == "" || len(key) > 64 || !utf8.ValidString(key) || strings.ContainsAny(key, "\x00\uFFFD\r\n") {
			return nil, al.Reject(al.Invalid)
		}
		for i := 5; i < len(attr); i++ {
			b := attr[i]
			if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-') {
				return nil, al.Reject(al.Invalid)
			}
		}
		if _, dup := mapped[attr]; dup || seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		mapped[attr] = key
		seen[key] = true
		attrs = append(attrs, attr)
	}
	raw, e := htmlSelectRecords(ctx, src, in["selector"].(string), attrs)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	for _, x := range raw.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := x.(al.Inputs)["attributes"].(al.Inputs)
		row := al.Inputs{}
		for attr, key := range mapped {
			y := v[attr]
			if s, ok := y.(string); ok {
				bytes += len(s)
				if bytes > 65536 {
					return nil, al.Reject(al.Limit)
				}
			}
			row[key] = y
		}
		out = append(out, row)
	}
	return out, nil
}
func projectSavedNamedLeaves(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	name, e := xmlQueryName(in["target"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	var visit func(*xn, int64) error
	visit = func(n *xn, depth int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == name {
			if len(n.kids) > 0 {
				return al.Reject(al.Invalid)
			}
			if len(out) == 256 || n.text.Len() > 8192 || n.text.Len() > 65536-bytes {
				return al.Reject(al.Limit)
			}
			bytes += n.text.Len()
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "depth": depth, "text": n.text.String()})
		}
		for _, ch := range n.kids {
			if e := visit(ch, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(root, 0); e != nil {
		return nil, e
	}
	return out, nil
}
func normalizeSavedDeprecation(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	decode := func(a []any, structured bool) (any, error) {
		if len(a) == 0 {
			return nil, nil
		}
		if len(a) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		s, ok := a[0].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 128 {
			return nil, al.Reject(al.Limit)
		}
		s = strings.Trim(s, " \t")
		if structured {
			p, ok := strings.CutPrefix(s, "@")
			if !ok || len(p) > 16 {
				return nil, al.Reject(al.Invalid)
			}
			v, e := strconv.ParseInt(p, 10, 64)
			if e != nil || strconv.FormatInt(v, 10) != p || v < -999999999999999 || v > 999999999999999 {
				return nil, al.Reject(al.Invalid)
			}
			return v, nil
		}
		t, e := time.Parse(retryAfterIMF, s)
		if e != nil || t.Year() < 1900 || t.Format(retryAfterIMF) != s {
			return nil, al.Reject(al.Invalid)
		}
		return t.Unix(), nil
	}
	dep, e := decode(in["deprecation"].([]any), true)
	if e != nil {
		return nil, e
	}
	sunset, e := decode(in["sunset"].([]any), false)
	if e != nil {
		return nil, e
	}
	asof := in["as_of"].(int64)
	var ordered any
	if dep != nil && sunset != nil {
		ordered = dep.(int64) <= sunset.(int64)
	}
	return al.Inputs{"deprecation_unix": dep, "sunset_unix": sunset, "ordered": ordered, "deprecation_reached": dep != nil && dep.(int64) <= asof, "sunset_reached": sunset != nil && sunset.(int64) <= asof}, nil
}
func auditSavedPartialWindow(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	l, s, end, n := in["complete_length"].(int64), in["start"].(int64), in["end_exclusive"].(int64), in["body_bytes"].(int64)
	if l <= 0 || s < 0 || end <= s || end > l || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	v, e := decodeSavedContentRange(in["content_range"].([]any))
	if e != nil {
		return nil, e
	}
	cr := v.(al.Inputs)
	if cr["kind"] != "partial" {
		return nil, al.Reject(al.Invalid)
	}
	known := cr["complete_length"] != nil
	return al.Inputs{"same_window": cr["start"] == s && cr["end_inclusive"] == end-1, "complete_length_known": known, "same_complete_length": known && cr["complete_length"] == l, "body_matches_declaration": cr["declared_span_length"] == n, "body_matches_expected_window": end-s == n}, nil
}
func bindSavedScalarPath(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	template := in["template"].(string)
	if _, e := openAPIDeclaredSelect(al.Inputs{"text": in["text"], "method": in["method"], "path": template}); e != nil {
		return nil, e
	}
	v, e := matchLocalPathSegments(ctx, al.Inputs{"template": template, "path": in["saved_path"]})
	if e != nil {
		return nil, e
	}
	m := v.(al.Inputs)
	if m["matched"] != true {
		return nil, al.Reject(al.Unavailable)
	}
	params := m["parameters"].(al.Inputs)
	raw, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	item := raw.(al.Inputs)["paths"].(al.Inputs)[template].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	kinds := map[string]string{}
	for _, layer := range []al.Inputs{item, op} {
		x, has := layer["parameters"]
		if !has {
			continue
		}
		a, ok := x.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 64 {
			return nil, al.Reject(al.Limit)
		}
		local := map[string]bool{}
		for _, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			p, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, ref := p["$ref"]; ref {
				return nil, al.Reject(al.Invalid)
			}
			loc, ok := p["in"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if loc != "path" {
				if loc != "query" && loc != "header" && loc != "cookie" {
					return nil, al.Reject(al.Invalid)
				}
				continue
			}
			for k := range p {
				if k != "name" && k != "in" && k != "required" && k != "schema" && k != "description" {
					return nil, al.Reject(al.Invalid)
				}
			}
			name, ok := p["name"].(string)
			if !ok || p["required"] != true || params[name] == nil {
				return nil, al.Reject(al.Invalid)
			}
			if local[name] {
				return nil, al.Reject(al.Conflict)
			}
			local[name] = true
			schema, ok := p["schema"].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			t, ok := schema["type"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if t == "integer" {
				if len(schema) != 2 || schema["format"] != "int64" {
					return nil, al.Reject(al.Invalid)
				}
			} else if len(schema) != 1 || (t != "string" && t != "boolean") {
				return nil, al.Reject(al.Invalid)
			}
			kinds[name] = t
		}
	}
	if len(params) != len(kinds) {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Inputs{}
	for key, raw := range params {
		s := raw.(string)
		switch kinds[key] {
		case "string":
			out[key] = s
		case "boolean":
			if s != "true" && s != "false" {
				return nil, al.Reject(al.Invalid)
			}
			out[key] = s == "true"
		case "integer":
			x, e := strconv.ParseInt(s, 10, 64)
			if e != nil || strconv.FormatInt(x, 10) != s {
				return nil, al.Reject(al.Invalid)
			}
			out[key] = x
		}
	}
	return out, nil
}
func projectSavedServerVariables(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	src := in["text"].(string)
	if _, e := openAPIDeclaredScan(src); e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(src))
	if e != nil {
		return nil, e
	}
	raw, exists := v.(al.Inputs)["servers"]
	if !exists {
		return []any{}, nil
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		template, ok := m["url"].(string)
		if !ok || template == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(template) > 2048 {
			return nil, al.Reject(al.Limit)
		}
		if strings.ContainsAny(template, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		placeholders := map[string]bool{}
		for j := 0; j < len(template); j++ {
			if template[j] == '}' {
				return nil, al.Reject(al.Invalid)
			}
			if template[j] != '{' {
				continue
			}
			k := strings.IndexByte(template[j+1:], '}')
			if k < 0 {
				return nil, al.Reject(al.Invalid)
			}
			name := template[j+1 : j+1+k]
			if !localUnreserved(name) || len(name) > 64 {
				return nil, al.Reject(al.Invalid)
			}
			placeholders[name] = true
			j += k + 1
		}
		vars := al.Inputs{}
		if raw, exists := m["variables"]; exists {
			v, ok := raw.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			vars = v
		}
		if len(vars) > 32 {
			return nil, al.Reject(al.Limit)
		}
		if len(vars) != len(placeholders) {
			return nil, al.Reject(al.Invalid)
		}
		names := []string{}
		for name := range placeholders {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, key := range names {
			v, ok := vars[key].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			def, ok := v["default"].(string)
			if !ok || len(def) > 1024 {
				return nil, al.Reject(al.Invalid)
			}
			count := int64(0)
			var index any
			if raw, exists := v["enum"]; exists {
				a, ok := raw.([]any)
				if !ok || len(a) == 0 {
					return nil, al.Reject(al.Invalid)
				}
				if len(a) > 64 {
					return nil, al.Reject(al.Limit)
				}
				seen := map[string]bool{}
				for j, y := range a {
					s, ok := y.(string)
					if !ok || len(s) > 1024 {
						return nil, al.Reject(al.Invalid)
					}
					if seen[s] {
						return nil, al.Reject(al.Conflict)
					}
					seen[s] = true
					if s == def {
						index = int64(j)
					}
				}
				if index == nil {
					return nil, al.Reject(al.Invalid)
				}
				count = int64(len(a))
			}
			out = append(out, al.Inputs{"server_ordinal": int64(i + 1), "name": key, "enum_count": count, "default_enum_index": index})
		}
	}
	return out, nil
}
