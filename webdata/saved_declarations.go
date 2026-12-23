package webdata

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedDeclarations(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_attribute_tokens", al.Ports{"html": al.String, "selector": al.String, "attribute": al.String}, al.Records, projectSavedAttributeTokens},
		{"html.extract_embedded_json_object", al.Ports{"html": al.String, "id": al.String}, al.Object, extractSavedEmbeddedJSONObject},
		{"http.decode_content_languages", al.Ports{"values": al.Array}, al.Array, decodeSavedContentLanguages},
		{"http.decode_common_preferences", al.Ports{"values": al.Array}, al.Object, decodeSavedCommonPreferences},
		{"openapi.project_declared_response_statuses", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectDeclaredStatuses},
		{"openapi.project_declared_parameter_requirements", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectDeclaredParameters},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func declarationSpaces(r rune) bool { return strings.ContainsRune(" \t\n\r\f", r) }

func projectSavedAttributeTokens(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	attr := in["attribute"].(string)
	// Only standard or author-defined class-like data token lists; no generic
	// event, action, reference, or credential-shaped attribute reads.
	if attr != "class" && attr != "rel" && attr != "part" {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := htmlSelectRecords(ctx, in["html"].(string), in["selector"].(string), []string{attr})
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	for _, v := range raw.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := v.(al.Inputs)["attributes"].(al.Inputs)[attr]
		tokens := []any{}
		if x != nil {
			for _, s := range strings.FieldsFunc(x.(string), declarationSpaces) {
				if len(tokens) == 64 || len(s) > 256 || len(s) > 65536-bytes {
					return nil, al.Reject(al.Limit)
				}
				if strings.ContainsAny(s, "\x00\uFFFD") {
					return nil, al.Reject(al.Invalid)
				}
				bytes += len(s)
				tokens = append(tokens, s)
			}
		}
		out = append(out, al.Inputs{"present": x != nil, "tokens": tokens})
	}
	return out, nil
}

func extractSavedEmbeddedJSONObject(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	id, src := in["id"].(string), in["html"].(string)
	if len(src) > 256<<10 || len(id) > 256 {
		return nil, al.Reject(al.Limit)
	}
	if id == "" || strings.IndexFunc(id, declarationSpaces) >= 0 || !utf8.ValidString(id) || !utf8.ValidString(src) || strings.ContainsAny(id, "\x00\uFFFD") || strings.ContainsAny(src, "\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	root, e := boundedHTMLSelectDOM(ctx, src)
	if e != nil {
		return nil, e
	}
	var match *html.Node
	var walk func(*html.Node, int) error
	count := 0
	walk = func(n *html.Node, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		count++
		if count > 8192 || depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if n.Type == html.ElementNode {
			if n.Namespace != "" || n.Data == "template" {
				return nil
			}
			if Attr(n, "id") == id {
				if match != nil {
					return al.Reject(al.Conflict)
				}
				match = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if e := walk(c, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, 0); e != nil {
		return nil, e
	}
	if match == nil {
		return nil, al.Reject(al.Unavailable)
	}
	a := selectAttrs(match)
	_, hasSrc := a["src"]
	if match.Data != "script" || a["type"] != "application/json" || hasSrc {
		return nil, al.Reject(al.Invalid)
	}
	var b strings.Builder
	for x := match.FirstChild; x != nil; x = x.NextSibling {
		if x.Type != html.TextNode {
			return nil, al.Reject(al.Invalid)
		}
		if len(x.Data) > 65536-b.Len() {
			return nil, al.Reject(al.Limit)
		}
		b.WriteString(x.Data)
	}
	v, e := al.Decode([]byte(b.String()))
	if e != nil {
		return nil, e
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	var check func(any) error
	check = func(v any) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		switch x := v.(type) {
		case string:
			if strings.ContainsRune(x, '\uFFFD') {
				return al.Reject(al.Invalid)
			}
		case al.Inputs:
			for k, w := range x {
				if strings.ContainsRune(k, '\uFFFD') {
					return al.Reject(al.Invalid)
				}
				if e := check(w); e != nil {
					return e
				}
			}
		case []any:
			for _, w := range x {
				if e := check(w); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e := check(obj); e != nil {
		return nil, e
	}
	return obj, nil
}

// Accept only visible ASCII field text plus horizontal OWS; split commas
// without any quoted/escaped syntax in these two deliberately narrow profiles.
func savedDeclarationList(ctx context.Context, v []any) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(v) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []string{}
	bytes := 0
	for _, raw := range v {
		s, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for part := range strings.SplitSeq(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			t := strings.Trim(part, " \t")
			if t == "" {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, t)
		}
	}
	return out, nil
}
func decodeSavedContentLanguages(ctx context.Context, in al.Inputs) (any, error) {
	tags, e := savedDeclarationList(ctx, in["values"].([]any))
	if e != nil {
		return nil, e
	}
	out := []any{}
	seen := map[string]bool{}
	for _, tag := range tags {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(tag) > 63 {
			return nil, al.Reject(al.Limit)
		}
		for i, p := range strings.Split(tag, "-") {
			if len(p) < 1 || len(p) > 8 || (i == 0 && len(p) < 2) {
				return nil, al.Reject(al.Invalid)
			}
			for j := 0; j < len(p); j++ {
				c := p[j]
				if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		k := strings.ToLower(tag)
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		out = append(out, k)
	}
	return out, nil
}
func decodeSavedCommonPreferences(ctx context.Context, in al.Inputs) (any, error) {
	items, e := savedDeclarationList(ctx, in["values"].([]any))
	if e != nil {
		return nil, e
	}
	out := al.Inputs{"respond_async": false, "return": nil, "wait_seconds": nil}
	seen := map[string]bool{}
	for _, item := range items {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, v, eq := strings.Cut(item, "=")
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		switch k {
		case "respond-async":
			if eq {
				return nil, al.Reject(al.Invalid)
			}
			out["respond_async"] = true
		case "return":
			if !eq || (v != "minimal" && v != "representation") {
				return nil, al.Reject(al.Invalid)
			}
			out["return"] = v
		case "wait":
			if !eq || v == "" || len(v) > 19 {
				return nil, al.Reject(al.Invalid)
			}
			for i := 0; i < len(v); i++ {
				if v[i] < '0' || v[i] > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			out["wait_seconds"] = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}
func savedDeclaredOperation(ctx context.Context, in al.Inputs) (al.Inputs, al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, nil, e
	}
	item := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	if _, ref := item["$ref"]; ref {
		return nil, nil, al.Reject(al.Invalid)
	}
	return item, item[strings.ToLower(in["method"].(string))].(al.Inputs), nil
}
func projectDeclaredStatuses(ctx context.Context, in al.Inputs) (any, error) {
	_, op, e := savedDeclaredOperation(ctx, in)
	if e != nil {
		return nil, e
	}
	m, ok := op["responses"].(al.Inputs)
	if !ok || len(m) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []any{}
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := m[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ref := v["$ref"]; ref {
			return nil, al.Reject(al.Invalid)
		}
		class := "exact"
		switch {
		case k == "default":
			class = "default"
		case len(k) != 3 || k[0] < '1' || k[0] > '5':
			return nil, al.Reject(al.Invalid)
		case k[1:] == "XX":
			class = "range"
		case k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9':
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"selector": k, "kind": class})
	}
	return out, nil
}
func projectDeclaredParameters(ctx context.Context, in al.Inputs) (any, error) {
	item, op, e := savedDeclaredOperation(ctx, in)
	if e != nil {
		return nil, e
	}
	type key struct{ location, name string }
	values := map[key]al.Inputs{}
	for _, src := range []al.Inputs{item, op} {
		raw, exists := src["parameters"]
		if !exists {
			continue
		}
		a, ok := raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		local := map[key]bool{}
		for _, x := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			m, ok := x.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, ref := m["$ref"]; ref {
				return nil, al.Reject(al.Invalid)
			}
			name, nok := m["name"].(string)
			loc, lok := m["in"].(string)
			if !nok || !lok || strings.ContainsRune(name, '\uFFFD') {
				return nil, al.Reject(al.Invalid)
			}
			if e := openAPIDeclaredText(name); e != nil {
				return nil, e
			}
			switch loc {
			case "query", "path":
			case "header":
				if scanCacheToken(name, 0) != len(name) {
					return nil, al.Reject(al.Invalid)
				}
				name = strings.ToLower(name)
			default:
				return nil, al.Reject(al.Invalid)
			}
			req := false
			if x, ok := m["required"]; ok {
				b, valid := x.(bool)
				if !valid {
					return nil, al.Reject(al.Invalid)
				}
				req = b
			}
			if loc == "path" && !req {
				return nil, al.Reject(al.Invalid)
			}
			k := key{loc, name}
			if local[k] {
				return nil, al.Reject(al.Conflict)
			}
			local[k] = true
			values[k] = al.Inputs{"name": name, "location": loc, "required": req}
		}
	}
	keys := make([]key, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int {
		if n := strings.Compare(a.location, b.location); n != 0 {
			return n
		}
		return strings.Compare(a.name, b.name)
	})
	out := []any{}
	for _, k := range keys {
		out = append(out, values[k])
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
