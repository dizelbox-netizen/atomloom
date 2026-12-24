package webdata

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebMetadataWave40(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"api.project_saved_graphql_possible_types", al.Ports{"text": al.String}, al.Records, projectMetadataPossibleTypes},
		{"api.project_saved_graphql_input_defaults", al.Ports{"text": al.String}, al.Records, projectMetadataInputDefaults},
		{"html.project_authored_select_selection", al.Ports{"html": al.String, "select_id": al.String}, al.Object, projectMetadataSelect},
		{"openapi.project_named_pattern_property_shapes", al.Ports{"text": al.String, "name": al.String}, al.Records, projectMetadataPatterns},
		{"http.compare_saved_validator_profiles", al.Ports{"before": al.Object, "after": al.Object}, al.Object, compareMetadataValidators},
		{"http.audit_saved_preference_application", al.Ports{"requested": al.Records, "applied": al.Records}, al.Object, auditMetadataPreferences},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedMetaClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func savedMetaGraphQLName(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func savedMetaJSON(ctx context.Context, in al.Inputs) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	t := in["text"].(string)
	if len(t) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(t))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func projectMetadataPossibleTypes(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedMetaJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	if m["kind"] != "UNION" && m["kind"] != "INTERFACE" {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["possibleTypes"].([]any)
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
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		name, ok := r["name"].(string)
		if !ok || !savedMetaGraphQLName(name) {
			return nil, al.Reject(al.Invalid)
		}
		if k, has := r["kind"]; has && k != "OBJECT" {
			return nil, al.Reject(al.Invalid)
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "name": name})
	}
	return out, nil
}
func projectMetadataInputDefaults(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedMetaJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	if m["kind"] != "INPUT_OBJECT" {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["inputFields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := r["name"].(string)
		if !ok || !savedMetaGraphQLName(n) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[n] {
			return nil, al.Reject(al.Conflict)
		}
		seen[n] = true
		typ, ok := r["type"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		kind, ok := typ["kind"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "NON_NULL", "LIST", "SCALAR", "ENUM", "INPUT_OBJECT":
		default:
			return nil, al.Reject(al.Invalid)
		}
		def, has := r["defaultValue"]
		if !has {
			return nil, al.Reject(al.Invalid)
		}
		hasDefault := def != nil
		if hasDefault {
			s, ok := def.(string)
			if !ok || len(s) > 4096 {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "name": n, "outer_non_null": kind == "NON_NULL", "default_present": hasDefault, "required_by_declaration": kind == "NON_NULL" && !hasDefault})
	}
	return out, nil
}
func projectMetadataSelect(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	target, e := savedUniqueBrowserElement(ctx, doc, in["select_id"].(string))
	if e != nil {
		return nil, e
	}
	if !htmlDocIs(target, "select") {
		return nil, al.Reject(al.Invalid)
	}
	_, multiple := selectAttrs(target)["multiple"]
	out := []any{}
	var count int64
	e = htmlDocVisit(target, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "select") {
			return false, nil
		}
		if !htmlDocIs(n, "option") {
			return true, nil
		}
		count++
		if count > 512 {
			return false, al.Reject(al.Limit)
		}
		if _, has := selectAttrs(n)["selected"]; has {
			out = append(out, count)
		}
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"multiple_authored": multiple, "option_count": count, "selected_ordinals": out, "multiple_selected_without_multiple": !multiple && len(out) > 1}, nil
}
func projectMetadataPatterns(ctx context.Context, in al.Inputs) (any, error) {
	m, e := savedMetaJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	version, ok := m["openapi"].(string)
	if !ok || !strings.HasPrefix(version, "3.1.") || !openAPIDeclaredVersion(version) {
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
	if name == "" || len(name) > 128 || !savedMetaClean(name) {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := schemas[name].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if r["type"] != "object" {
		return nil, al.Reject(al.Invalid)
	}
	if _, ref := r["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	raw, has := r["patternProperties"]
	out := []any{}
	if !has {
		return out, nil
	}
	props, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(props) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for i, k := range slices.Sorted(maps.Keys(props)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(k) > 512 || !savedMetaClean(k) {
			return nil, al.Reject(al.Invalid)
		}
		mode := "object"
		var kind any
		switch x := props[k].(type) {
		case bool:
			if x {
				mode = "true"
			} else {
				mode = "false"
			}
		case al.Inputs:
			if t, has := x["type"]; has {
				s, ok := t.(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				switch s {
				case "object", "array", "string", "integer", "number", "boolean", "null":
				default:
					return nil, al.Reject(al.Invalid)
				}
				kind = s
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "pattern": k, "shape": mode, "declared_type": kind})
	}
	return out, nil
}
func compareMetadataValidators(ctx context.Context, in al.Inputs) (any, error) {
	type profile struct {
		tag      *savedEntityTag
		modified string
	}
	parse := func(r al.Inputs) (profile, error) {
		p := profile{}
		if len(r) != 2 {
			return p, al.Reject(al.Invalid)
		}
		raw, has := r["etag"]
		if !has {
			return p, al.Reject(al.Invalid)
		}
		if raw != nil {
			s, ok := raw.(string)
			if !ok {
				return p, al.Reject(al.Invalid)
			}
			v, e := oneSavedEntityTag([]any{s})
			if e != nil {
				return p, e
			}
			p.tag = &v
		}
		raw, has = r["last_modified"]
		if !has {
			return p, al.Reject(al.Invalid)
		}
		if raw != nil {
			s, ok := raw.(string)
			if !ok || len(s) != 29 {
				return p, al.Reject(al.Invalid)
			}
			t, e := http.ParseTime(s)
			if e != nil || t.UTC().Format(http.TimeFormat) != s {
				return p, al.Reject(al.Invalid)
			}
			p.modified = s
		}
		return p, nil
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, e := parse(in["before"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	b, e := parse(in["after"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	var exact, weak, modified any
	if a.tag != nil && b.tag != nil {
		exact = *a.tag == *b.tag
		weak = a.tag.opaque == b.tag.opaque
	}
	if a.modified != "" && b.modified != "" {
		modified = a.modified == b.modified
	}
	return al.Inputs{"before_tag_present": a.tag != nil, "after_tag_present": b.tag != nil, "same_exact_tag": exact, "same_opaque_tag": weak, "before_date_present": a.modified != "", "after_date_present": b.modified != "", "same_last_modified": modified}, nil
}
func auditMetadataPreferences(ctx context.Context, in al.Inputs) (any, error) {
	type preference struct {
		ordinal int64
		value   any
	}
	parse := func(a []any) (map[string]preference, error) {
		out := map[string]preference{}
		if len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		for i, v := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok || len(r) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			n, ok := r["name"].(string)
			if !ok || n == "" || len(n) > 128 {
				return nil, al.Reject(al.Invalid)
			}
			for i := range len(n) {
				if !linkHeaderTchar(n[i]) {
					return nil, al.Reject(al.Invalid)
				}
			}
			n = strings.ToLower(n)
			if _, has := out[n]; has {
				return nil, al.Reject(al.Conflict)
			}
			raw, has := r["value"]
			if !has {
				return nil, al.Reject(al.Invalid)
			}
			if raw != nil {
				s, ok := raw.(string)
				if !ok || len(s) > 512 || !savedMetaClean(s) {
					return nil, al.Reject(al.Invalid)
				}
			}
			out[n] = preference{int64(i + 1), raw}
		}
		return out, nil
	}
	requested, applied := in["requested"].([]any), in["applied"].([]any)
	a, e := parse(requested)
	if e != nil {
		return nil, e
	}
	b, e := parse(applied)
	if e != nil {
		return nil, e
	}
	matches, missing, extra := []any{}, []any{}, []any{}
	for i, v := range requested {
		n := strings.ToLower(v.(al.Inputs)["name"].(string))
		if p, has := b[n]; has {
			matches = append(matches, al.Inputs{"requested_ordinal": int64(i + 1), "applied_ordinal": p.ordinal, "value_matches": a[n].value == p.value})
		} else {
			missing = append(missing, int64(i+1))
		}
	}
	for i, v := range applied {
		n := strings.ToLower(v.(al.Inputs)["name"].(string))
		if _, has := a[n]; !has {
			extra = append(extra, int64(i+1))
		}
	}
	return al.Inputs{"matched": matches, "requested_only": missing, "applied_only": extra}, nil
}
