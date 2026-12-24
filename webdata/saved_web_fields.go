package webdata

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebFields(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.verify_saved_content_digest", al.Ports{"data": al.String, "values": al.Array}, al.Records, verifyFieldContentDigest},
		{"api.project_saved_graphql_error_paths", al.Ports{"text": al.String}, al.Records, projectFieldGraphQLPaths},
		{"api.audit_saved_jsonapi_sparse_fields", al.Ports{"text": al.String, "fields": al.Object}, al.Records, auditFieldSparseJSONAPI},
		{"html.project_form_submit_override_presence", al.Ports{"html": al.String}, al.Records, projectFieldSubmitOverrides},
		{"xml.project_xlink_declaration_shapes", al.Ports{"text": al.String}, al.Records, projectFieldXLinks},
		{"openapi.project_named_integer_constraints", al.Ports{"text": al.String, "name": al.String}, al.Object, projectFieldIntegerSchema},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func webFieldsClean(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func webFieldsJSON(ctx context.Context, in al.Inputs) (al.Inputs, error) {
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
func verifyFieldContentDigest(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["data"].(string)
	if len(raw) > base64.StdEncoding.EncodedLen(256<<10) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(raw)
	if e != nil || base64.StdEncoding.EncodeToString(b) != raw {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	fields := in["values"].([]any)
	if len(fields) == 0 || len(fields) > 2 {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[string]bool{}
	out := []any{}
	for _, v := range fields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || len(s) > 128 {
			return nil, al.Reject(al.Invalid)
		}
		alg, value, ok := strings.Cut(s, "=:")
		if !ok || !strings.HasSuffix(value, ":") {
			return nil, al.Reject(al.Invalid)
		}
		value = strings.TrimSuffix(value, ":")
		if seen[alg] {
			return nil, al.Reject(al.Conflict)
		}
		seen[alg] = true
		var expected string
		switch alg {
		case "sha-256":
			h := sha256.Sum256(b)
			expected = base64.StdEncoding.EncodeToString(h[:])
		case "sha-512":
			h := sha512.Sum512(b)
			expected = base64.StdEncoding.EncodeToString(h[:])
		default:
			return nil, al.Reject(al.Invalid)
		}
		decoded, e := base64.StdEncoding.Strict().DecodeString(value)
		if e != nil || base64.StdEncoding.EncodeToString(decoded) != value || len(value) != len(expected) {
			return nil, al.Reject(al.Invalid)
		}
		if alg == "sha-256" && len(decoded) != 32 || alg == "sha-512" && len(decoded) != 64 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"algorithm": alg, "matches": expected == value})
	}
	return out, nil
}
func projectFieldGraphQLPaths(ctx context.Context, in al.Inputs) (any, error) {
	m, e := webFieldsJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	raw, has := m["errors"]
	if !has {
		return out, nil
	}
	a, ok := raw.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		msg, ok := r["message"].(string)
		if !ok || msg == "" {
			return nil, al.Reject(al.Invalid)
		}
		raw, has := r["path"]
		var names, indices int64
		if has {
			p, ok := raw.([]any)
			if !ok || len(p) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if len(p) > 64 {
				return nil, al.Reject(al.Limit)
			}
			for _, v := range p {
				switch t := v.(type) {
				case string:
					if !webFieldsClean(t) || len(t) > 128 {
						return nil, al.Reject(al.Invalid)
					}
					names++
				case int64:
					if t < 0 {
						return nil, al.Reject(al.Invalid)
					}
					indices++
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "path_present": has, "field_segments": names, "index_segments": indices})
	}
	return out, nil
}
func auditFieldSparseJSONAPI(ctx context.Context, in al.Inputs) (any, error) {
	m, e := webFieldsJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	policy := in["fields"].(al.Inputs)
	if len(policy) > 64 {
		return nil, al.Reject(al.Limit)
	}
	fields := map[string]map[string]bool{}
	for k, raw := range policy {
		if !webFieldsClean(k) || len(k) > 128 {
			return nil, al.Reject(al.Invalid)
		}
		a, ok := raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		names := map[string]bool{}
		for _, v := range a {
			s, ok := v.(string)
			if !ok || !webFieldsClean(s) || len(s) > 128 {
				return nil, al.Reject(al.Invalid)
			}
			if names[s] {
				return nil, al.Reject(al.Conflict)
			}
			names[s] = true
		}
		fields[k] = names
	}
	raw, has := m["data"]
	if !has {
		return nil, al.Reject(al.Invalid)
	}
	var primary []any
	switch v := raw.(type) {
	case nil:
	case al.Inputs:
		primary = []any{v}
	case []any:
		primary = v
	default:
		return nil, al.Reject(al.Invalid)
	}
	included := []any{}
	if raw, has := m["included"]; has {
		var ok bool
		included, ok = raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	if len(primary) > 128 || len(included) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, set := range [][]any{primary, included} {
		for _, v := range set {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			typ, ok := r["type"].(string)
			if !ok || !webFieldsClean(typ) || len(typ) > 128 {
				return nil, al.Reject(al.Invalid)
			}
			allowed, listed := fields[typ]
			seen := map[string]bool{}
			for _, part := range []string{"attributes", "relationships"} {
				if raw, has := r[part]; has {
					o, ok := raw.(al.Inputs)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					if len(o) > 128 {
						return nil, al.Reject(al.Limit)
					}
					for name := range o {
						if !webFieldsClean(name) || len(name) > 128 {
							return nil, al.Reject(al.Invalid)
						}
						if seen[name] {
							return nil, al.Reject(al.Conflict)
						}
						seen[name] = true
					}
				}
			}
			var extra any
			if listed {
				count := int64(0)
				for k := range seen {
					if !allowed[k] {
						count++
					}
				}
				extra = count
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "fieldset_declared": listed, "field_count": int64(len(seen)), "outside_fieldset": extra})
		}
	}
	return out, nil
}
func projectFieldSubmitOverrides(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "button") && !htmlDocIs(n, "input") {
			return true, nil
		}
		a := selectAttrs(n)
		typ := strings.ToLower(a["type"])
		if htmlDocIs(n, "button") && typ == "" {
			typ = "submit"
		}
		if typ != "submit" && !(htmlDocIs(n, "input") && typ == "image") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		flags := al.Inputs{}
		for _, k := range []string{"form", "formaction", "formenctype", "formmethod", "formnovalidate", "formtarget"} {
			_, has := a[k]
			flags[k] = has
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "type": typ, "overrides": flags})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectFieldXLinks(ctx context.Context, in al.Inputs) (any, error) {
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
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
		a := map[string]string{}
		for _, v := range n.a {
			if v.Name.Space == "http://www.w3.org/1999/xlink" {
				a[v.Name.Local] = v.Value
			}
		}
		if len(a) > 0 {
			if len(out) == 256 {
				return nil, al.Reject(al.Limit)
			}
			typ, has := a["type"]
			if !has {
				return nil, al.Reject(al.Invalid)
			}
			switch typ {
			case "simple", "extended", "locator", "arc", "resource", "title":
			default:
				return nil, al.Reject(al.Invalid)
			}
			flags := al.Inputs{}
			for _, k := range []string{"href", "role", "arcrole", "title", "label", "from", "to", "show", "actuate"} {
				_, exists := a[k]
				flags[k] = exists
			}
			for k := range a {
				if k == "type" {
					continue
				}
				if _, exists := flags[k]; !exists {
					return nil, al.Reject(al.Invalid)
				}
			}
			out = append(out, al.Inputs{"ordinal": ordinal, "type": typ, "present": flags})
		}
		for i := len(n.kids) - 1; i >= 0; i-- {
			pending = append(pending, n.kids[i])
		}
	}
	return out, nil
}
func projectFieldIntegerSchema(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := webFieldsJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	vers, ok := doc["openapi"].(string)
	if !ok || !strings.HasPrefix(vers, "3.1.") || !openAPIDeclaredVersion(vers) {
		return nil, al.Reject(al.Version)
	}
	comps, ok := doc["components"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schemas, ok := comps["schemas"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	name := in["name"].(string)
	if !webFieldsClean(name) || len(name) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	raw, present := schemas[name]
	if !present {
		return nil, al.Reject(al.Unavailable)
	}
	s, ok := raw.(al.Inputs)
	if !ok || s["type"] != "integer" {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Inputs{"minimum": nil, "maximum": nil, "exclusive_minimum": nil, "exclusive_maximum": nil, "multiple_of": nil}
	renames := map[string]string{"minimum": "minimum", "maximum": "maximum", "exclusiveMinimum": "exclusive_minimum", "exclusiveMaximum": "exclusive_maximum", "multipleOf": "multiple_of"}
	for _, k := range slices.Sorted(maps.Keys(s)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "type" {
			continue
		}
		if k == "format" {
			if s[k] != "int64" {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		key, ok := renames[k]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := s[k].(int64)
		if !ok || k == "multipleOf" && n <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[key] = n
	}
	return out, nil
}
