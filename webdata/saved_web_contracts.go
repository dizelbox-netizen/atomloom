package webdata

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebContracts(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.group_saved_vary_key_observations", al.Ports{"names": al.Array, "observations": al.Records}, al.Records, groupContractVary},
		{"api.project_saved_graphql_root_types", al.Ports{"text": al.String}, al.Records, projectContractRoots},
		{"api.audit_saved_graphql_directive_locations", al.Ports{"definitions": al.Records, "uses": al.Records}, al.Records, auditContractDirectives},
		{"html.project_authored_integrity_declarations", al.Ports{"html": al.String}, al.Records, projectContractIntegrity},
		{"html.audit_authored_accesskey_collisions", al.Ports{"html": al.String}, al.Records, auditContractAccessKeys},
		{"openapi.project_named_schema_read_write_fields", al.Ports{"text": al.String, "name": al.String}, al.Records, projectContractReadWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func webContractClean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && strings.IndexFunc(s, unicode.IsControl) < 0
}
func webContractToken(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		if !linkHeaderTchar(s[i]) {
			return false
		}
	}
	return true
}
func webContractGraphQLName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func webContractJSON(ctx context.Context, in al.Inputs) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["text"].(string)
	if len(text) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(text))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func groupContractVary(ctx context.Context, in al.Inputs) (any, error) {
	names, obs := in["names"].([]any), in["observations"].([]any)
	if len(names) > 32 || len(obs) > 256 {
		return nil, al.Reject(al.Limit)
	}
	fields := []string{}
	seen := map[string]bool{}
	for _, v := range names {
		s, ok := v.(string)
		if !ok || !webContractToken(s) || s == "*" {
			return nil, al.Reject(al.Invalid)
		}
		s = strings.ToLower(s)
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		fields = append(fields, s)
	}
	groups := map[string]int64{}
	out := []any{}
	total := 0
	for i, v := range obs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) > 32 {
			return nil, al.Reject(al.Invalid)
		}
		normalized := al.Inputs{}
		for k, v := range row {
			if !webContractToken(k) {
				return nil, al.Reject(al.Invalid)
			}
			k = strings.ToLower(k)
			if !seen[k] {
				return nil, al.Reject(al.Invalid)
			}
			if _, exists := normalized[k]; exists {
				return nil, al.Reject(al.Conflict)
			}
			a, ok := v.([]any)
			if !ok || len(a) > 16 {
				return nil, al.Reject(al.Invalid)
			}
			for _, v := range a {
				s, ok := v.(string)
				if !ok || !webContractClean(s) || len(s) > 1024 {
					return nil, al.Reject(al.Invalid)
				}
				total += len(s)
				if total > 256<<10 {
					return nil, al.Reject(al.Limit)
				}
			}
			normalized[k] = a
		}
		parts := []any{}
		for _, k := range fields {
			parts = append(parts, normalized[k])
		}
		bits, e := json.Marshal(parts)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		key := string(bits)
		first := groups[key]
		if first == 0 {
			first = int64(i + 1)
			groups[key] = first
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "first_equivalent_ordinal": first})
	}
	return out, nil
}
func projectContractRoots(ctx context.Context, in al.Inputs) (any, error) {
	m, e := webContractJSON(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, role := range []string{"query", "mutation", "subscription"} {
		raw, has := m[role+"Type"]
		if !has || raw == nil {
			if role == "query" {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := r["name"].(string)
		if !ok || !webContractGraphQLName(n) {
			return nil, al.Reject(al.Invalid)
		}
		if k, has := r["kind"]; has && k != "OBJECT" {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"role": role, "name": n})
	}
	return out, nil
}
func webContractLocation(s string) bool {
	switch s {
	case "QUERY", "MUTATION", "SUBSCRIPTION", "FIELD", "FRAGMENT_DEFINITION", "FRAGMENT_SPREAD", "INLINE_FRAGMENT", "VARIABLE_DEFINITION", "SCHEMA", "SCALAR", "OBJECT", "FIELD_DEFINITION", "ARGUMENT_DEFINITION", "INTERFACE", "UNION", "ENUM", "ENUM_VALUE", "INPUT_OBJECT", "INPUT_FIELD_DEFINITION":
		return true
	}
	return false
}
func auditContractDirectives(ctx context.Context, in al.Inputs) (any, error) {
	defs, uses := in["definitions"].([]any), in["uses"].([]any)
	if len(defs) > 128 || len(uses) > 256 {
		return nil, al.Reject(al.Limit)
	}
	locations := map[string]map[string]bool{}
	for _, v := range defs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, a := r["name"].(string)
		list, b := r["locations"].([]any)
		if !a || !b || !webContractGraphQLName(n) || len(list) == 0 || len(list) > 19 {
			return nil, al.Reject(al.Invalid)
		}
		if locations[n] != nil {
			return nil, al.Reject(al.Conflict)
		}
		set := map[string]bool{}
		for _, v := range list {
			s, ok := v.(string)
			if !ok || !webContractLocation(s) {
				return nil, al.Reject(al.Invalid)
			}
			if set[s] {
				return nil, al.Reject(al.Conflict)
			}
			set[s] = true
		}
		locations[n] = set
	}
	out := []any{}
	for i, v := range uses {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, a := r["name"].(string)
		loc, b := r["location"].(string)
		if !a || !b || !webContractGraphQLName(n) || !webContractLocation(loc) {
			return nil, al.Reject(al.Invalid)
		}
		set, known := locations[n]
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "declared": known, "location_listed": set[loc]})
	}
	return out, nil
}
func webContractHTMLWalk(ctx context.Context, doc *html.Node, f func(*html.Node) (bool, error)) error {
	return htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		return f(n)
	})
}
func projectContractIntegrity(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	// Retain the script element itself, but never traverse inline script.
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) && !htmlDocIs(n, "script") {
			return false, nil
		}
		if !htmlDocIs(n, "script") && !htmlDocIs(n, "link") {
			return true, nil
		}
		a := selectAttrs(n)
		raw, has := a["integrity"]
		if has {
			if len(raw) > 4096 || len(out) == 128 {
				return false, al.Reject(al.Limit)
			}
			if !utf8.ValidString(raw) {
				return false, al.Reject(al.Invalid)
			}
			tokens := strings.Fields(raw)
			if len(tokens) == 0 || len(tokens) > 16 {
				return false, al.Reject(al.Invalid)
			}
			counts := al.Inputs{"sha256": int64(0), "sha384": int64(0), "sha512": int64(0)}
			seen := map[string]bool{}
			for _, t := range tokens {
				alg, encoded, ok := strings.Cut(t, "-")
				if !ok {
					return false, al.Reject(al.Invalid)
				}
				size := map[string]int{"sha256": 32, "sha384": 48, "sha512": 64}[alg]
				if size == 0 {
					return false, al.Reject(al.Invalid)
				}
				b, e := base64.StdEncoding.Strict().DecodeString(encoded)
				if e != nil || len(b) != size || base64.StdEncoding.EncodeToString(b) != encoded {
					return false, al.Reject(al.Invalid)
				}
				if seen[t] {
					return false, al.Reject(al.Conflict)
				}
				seen[t] = true
				counts[alg] = counts[alg].(int64) + 1
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "tag": n.Data, "digest_counts": counts})
		}
		return !htmlDocIs(n, "script"), nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func auditContractAccessKeys(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	first := map[rune]int64{}
	out := []any{}
	var ordinal int64
	e = webContractHTMLWalk(ctx, doc, func(n *html.Node) (bool, error) {
		ordinal++
		raw, has := selectAttrs(n)["accesskey"]
		if !has {
			return true, nil
		}
		if len(raw) > 128 {
			return false, al.Reject(al.Limit)
		}
		tokens := strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == '\r' || r == '\n' || r == '\t' || r == '\f' })
		if len(tokens) == 0 || len(tokens) > 16 {
			return false, al.Reject(al.Invalid)
		}
		seen := map[rune]bool{}
		for _, t := range tokens {
			if !webContractClean(t) || utf8.RuneCountInString(t) != 1 {
				return false, al.Reject(al.Invalid)
			}
			key, _ := utf8.DecodeRuneInString(t)
			if unicode.IsSpace(key) {
				return false, al.Reject(al.Invalid)
			}
			key = unicode.ToLower(key)
			if seen[key] {
				return false, al.Reject(al.Conflict)
			}
			seen[key] = true
			if len(out) == 256 {
				return false, al.Reject(al.Limit)
			}
			p := first[key]
			if p == 0 {
				p = ordinal
				first[key] = p
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "first_element_ordinal": p, "shared_with_earlier": p != ordinal})
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectContractReadWrite(ctx context.Context, in al.Inputs) (any, error) {
	m, e := webContractJSON(ctx, in)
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
	if name == "" || len(name) > 128 || !webContractClean(name) {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := schemas[name].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if r["type"] != "object" {
		return nil, al.Reject(al.Invalid)
	}
	props, ok := r["properties"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(props) > 128 {
		return nil, al.Reject(al.Limit)
	}
	required := map[string]bool{}
	if v, has := r["required"]; has {
		a, ok := v.([]any)
		if !ok || len(a) > 128 {
			return nil, al.Reject(al.Invalid)
		}
		for _, v := range a {
			s, ok := v.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, exists := props[s]; !exists {
				return nil, al.Reject(al.Invalid)
			}
			if required[s] {
				return nil, al.Reject(al.Conflict)
			}
			required[s] = true
		}
	}
	out := []any{}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "" || len(k) > 128 || !webContractClean(k) {
			return nil, al.Reject(al.Invalid)
		}
		p, ok := props[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := p["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		var read, write bool
		for _, flag := range []string{"readOnly", "writeOnly"} {
			if v, has := p[flag]; has {
				b, ok := v.(bool)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if flag == "readOnly" {
					read = b
				} else {
					write = b
				}
			}
		}
		if read && write {
			return nil, al.Reject(al.Conflict)
		}
		out = append(out, al.Inputs{"field": k, "read_only": read, "write_only": write, "required": required[k]})
	}
	return out, nil
}
