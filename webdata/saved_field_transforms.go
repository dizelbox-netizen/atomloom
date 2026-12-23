package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedFieldTransforms(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_selected_text_fields", al.Ports{"html": al.String, "fields": al.Records}, al.Object, projectSavedTextFields},
		{"html.project_named_meta_fields", al.Ports{"html": al.String, "names": al.Array}, al.Object, projectSavedMetaFields},
		{"html.extract_hreflang_alternates", al.Ports{"html": al.String}, al.Records, extractSavedAlternates},
		{"xml.project_scalar_content_runs", al.Ports{"text": al.String, "target": al.Object}, al.Records, projectSavedXMLRuns},
		{"openapi.bind_saved_scalar_query_inputs", al.Ports{"text": al.String, "method": al.String, "path": al.String, "query": al.String}, al.Object, bindSavedOpenAPIQuery},
		{"http.audit_saved_if_range_response", al.Ports{"condition": al.Array, "current_etag": al.Array, "last_modified": al.Object, "status": al.Int}, al.Object, auditSavedIfRange},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: s.out, Effect: al.Pure}, Apply: s.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedFieldName(x any) (string, error) {
	s, ok := x.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\uFFFD\r\n") {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 64 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func projectSavedTextFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	src := in["html"].(string)
	if len(src) > 128<<10 {
		return nil, al.Reject(al.Limit)
	}
	rules := in["fields"].([]any)
	if len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rules) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := al.Inputs{}
	bytes := 0
	for _, raw := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := savedFieldName(r["name"])
		if e != nil {
			return nil, e
		}
		if _, exists := out[name]; exists {
			return nil, al.Reject(al.Conflict)
		}
		selector, ok := r["selector"].(string)
		req, valid := r["required"].(bool)
		if !ok || !valid {
			return nil, al.Reject(al.Invalid)
		}
		v, e := htmlSelectElements(ctx, src, selector)
		if e != nil {
			return nil, e
		}
		rows := v.([]any)
		if len(rows) > 1 {
			return nil, al.Reject(al.Conflict)
		}
		if len(rows) == 0 {
			if req {
				return nil, al.Reject(al.Unavailable)
			}
			out[name] = nil
			continue
		}
		t := rows[0].(al.Inputs)["text"].(string)
		bytes += len(t)
		if bytes > 65536 {
			return nil, al.Reject(al.Limit)
		}
		out[name] = t
	}
	return out, nil
}
func projectSavedMetaFields(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	names := in["names"].([]any)
	if len(names) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(names) > 64 {
		return nil, al.Reject(al.Limit)
	}
	out := al.Inputs{}
	bytes := 0
	for _, x := range names {
		s, e := savedFieldName(x)
		if e != nil {
			return nil, e
		}
		if scanCacheToken(s, 0) != len(s) {
			return nil, al.Reject(al.Invalid)
		}
		k := strings.ToLower(s)
		if _, exists := out[k]; exists {
			return nil, al.Reject(al.Conflict)
		}
		out[k] = []any{}
	}
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "body") {
			return false, nil
		}
		if htmlDocIs(n, "meta") && n.Parent != nil && htmlDocIs(n.Parent, "head") {
			a := selectAttrs(n)
			key := strings.ToLower(a["name"])
			if vals, ok := out[key].([]any); ok {
				if len(vals) == 32 {
					return false, al.Reject(al.Limit)
				}
				var value any
				if x, exists := a["content"]; exists {
					bytes += len(x)
					if len(x) > 8192 || bytes > 65536 {
						return false, al.Reject(al.Limit)
					}
					value = x
				}
				out[key] = append(vals, value)
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func extractSavedAlternates(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	seen := map[string]bool{}
	bytes := 0
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "body") {
			return false, nil
		}
		if !htmlDocIs(n, "link") || n.Parent == nil || !htmlDocIs(n.Parent, "head") {
			return true, nil
		}
		a := selectAttrs(n)
		raw, ok := a["hreflang"]
		if !ok {
			return true, nil
		}
		alternate := false
		for _, t := range strings.FieldsFunc(a["rel"], func(r rune) bool { return strings.ContainsRune(" \t\n\r\f", r) }) {
			if len(t) == 9 && utf8.RuneCountInString(t) == 9 && strings.EqualFold(t, "alternate") {
				alternate = true
				break
			}
		}
		if !alternate {
			return true, nil
		}
		if len(raw) > 63 {
			return false, al.Reject(al.Limit)
		}
		for i, part := range strings.Split(raw, "-") {
			if len(part) == 0 || len(part) > 8 {
				return false, al.Reject(al.Invalid)
			}
			for j := 0; j < len(part); j++ {
				c := part[j]
				if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
					return false, al.Reject(al.Invalid)
				}
			}
		}
		k := strings.ToLower(raw)
		if seen[k] {
			return false, al.Reject(al.Conflict)
		}
		seen[k] = true
		href := strings.Trim(a["href"], " \t\n\r\f")
		if href == "" || strings.ContainsAny(href, "\x00\uFFFD\r\n") {
			return false, al.Reject(al.Invalid)
		}
		bytes += len(href)
		if len(href) > 2048 || bytes > 65536 || len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"language": k, "href": href})
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedXMLRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	name, e := xmlQueryName(in["target"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	src := in["text"].(string)
	if len(src) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	// This projection permits comments, but not directives or processing instructions.
	if _, e := parseBoundedXMLProfileContext(ctx, src, false, false); e != nil {
		return nil, e
	}
	// Re-read the admitted XML bytes with expanded names to retain the mixed
	// content order not represented by the text accumulator in the normal tree.
	d := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(src, "\ufeff")))
	type capture struct {
		depth int
		runs  []any
		text  strings.Builder
	}
	stack := []*capture{}
	all := []*capture{}
	depth, bytes, wireBytes := 0, 0, 2
	add := func(c *capture, r al.Inputs) error {
		raw, e := json.Marshal(r)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		wireBytes += len(raw) + 1
		if wireBytes > 252<<10 {
			return al.Reject(al.Limit)
		}
		c.runs = append(c.runs, r)
		return nil
	}
	flush := func(c *capture) error {
		if c.text.Len() == 0 {
			return nil
		}
		if len(c.runs) == 256 {
			return al.Reject(al.Limit)
		}
		if e := add(c, al.Inputs{"kind": "text", "text": c.text.String()}); e != nil {
			return e
		}
		c.text.Reset()
		return nil
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		switch x := t.(type) {
		case xml.ProcInst, xml.Directive:
			return nil, al.Reject(al.Invalid)
		case xml.StartElement:
			depth++
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				if p.depth+1 == depth {
					if e := flush(p); e != nil {
						return nil, e
					}
					if len(p.runs) == 256 {
						return nil, al.Reject(al.Limit)
					}
					if e := add(p, al.Inputs{"kind": "element", "local": x.Name.Local, "namespace": x.Name.Space}); e != nil {
						return nil, e
					}
				}
			}
			if x.Name == name {
				if len(all) == 128 {
					return nil, al.Reject(al.Limit)
				}
				c := &capture{depth: depth, runs: []any{}}
				stack = append(stack, c)
				all = append(all, c)
			}
		case xml.CharData:
			if len(stack) > 0 {
				c := stack[len(stack)-1]
				if c.depth == depth {
					bytes += len(x)
					if bytes > 65536 || len(x) > 8192-c.text.Len() {
						return nil, al.Reject(al.Limit)
					}
					c.text.Write([]byte(x))
				}
			}
		case xml.EndElement:
			if len(stack) > 0 && stack[len(stack)-1].depth == depth {
				if e := flush(stack[len(stack)-1]); e != nil {
					return nil, e
				}
				stack = stack[:len(stack)-1]
			}
			depth--
		}
	}
	out := []any{}
	for i, c := range all {
		out = append(out, al.Inputs{"occurrence": int64(i + 1), "runs": c.runs})
	}
	b, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}
func bindSavedOpenAPIQuery(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	raw, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	item := raw.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)
	op := item[strings.ToLower(in["method"].(string))].(al.Inputs)
	type decl struct {
		kind     string
		required bool
	}
	expected := map[string]decl{}
	for _, layer := range []al.Inputs{item, op} {
		raw, exists := layer["parameters"]
		if !exists {
			continue
		}
		values, ok := raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(values) > 64 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for _, v := range values {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			m, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, ref := m["$ref"]; ref {
				return nil, al.Reject(al.Invalid)
			}
			loc, ok := m["in"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if loc != "query" {
				if loc != "header" && loc != "path" && loc != "cookie" {
					return nil, al.Reject(al.Invalid)
				}
				continue
			}
			for k := range m {
				if k != "in" && k != "name" && k != "required" && k != "schema" && k != "description" {
					return nil, al.Reject(al.Invalid)
				}
			}
			key, e := savedFieldName(m["name"])
			if e != nil {
				return nil, e
			}
			if seen[key] {
				return nil, al.Reject(al.Conflict)
			}
			seen[key] = true
			required := false
			if x, yes := m["required"]; yes {
				var valid bool
				required, valid = x.(bool)
				if !valid {
					return nil, al.Reject(al.Invalid)
				}
			}
			s, ok := m["schema"].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			t, ok := s["type"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if (t == "integer" && (len(s) != 2 || s["format"] != "int64")) || (t != "integer" && (len(s) != 1 || t != "string" && t != "boolean")) {
				return nil, al.Reject(al.Invalid)
			}
			expected[key] = decl{t, required}
		}
	}
	values, e := urlDataQueryPairs(al.Inputs{"query": in["query"]})
	if e != nil {
		return nil, e
	}
	out := al.Inputs{}
	for _, raw := range values.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := raw.(al.Inputs)
		k, v := x["key"].(string), x["value"].(string)
		rule, ok := expected[k]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, has := out[k]; has {
			return nil, al.Reject(al.Conflict)
		}
		switch rule.kind {
		case "string":
			out[k] = v
		case "boolean":
			if v != "true" && v != "false" {
				return nil, al.Reject(al.Invalid)
			}
			out[k] = v == "true"
		case "integer":
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || strconv.FormatInt(n, 10) != v {
				return nil, al.Reject(al.Invalid)
			}
			out[k] = n
		}
	}
	for k, d := range expected {
		if _, has := out[k]; d.required && !has {
			return nil, al.Reject(al.Unavailable)
		}
	}
	return out, nil
}
func auditSavedIfRange(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	status := in["status"].(int64)
	if status != 200 && status != 206 {
		return nil, al.Reject(al.Invalid)
	}
	current := in["current_etag"].([]any)
	var tag savedEntityTag
	if len(current) != 0 {
		var e error
		tag, e = oneSavedEntityTag(current)
		if e != nil {
			return nil, e
		}
	}
	lm := in["last_modified"].(al.Inputs)
	date, has := lm["unix"]
	strong, ok := lm["strong"].(bool)
	if len(lm) != 2 || !has || !ok || date == nil && strong {
		return nil, al.Reject(al.Invalid)
	}
	if date != nil {
		if _, ok := date.(int64); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	values := in["condition"].([]any)
	if len(values) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := values[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	s := strings.Trim(raw, " \t")
	basis := "date"
	same := false
	if strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "W/") {
		t, e := oneSavedEntityTag(values)
		if e != nil {
			return nil, e
		}
		basis = "etag"
		same = len(current) == 1 && !tag.weak && !t.weak && tag.opaque == t.opaque
	} else {
		t, e := time.Parse(retryAfterIMF, s)
		if e != nil || t.Year() < 1900 || t.Format(retryAfterIMF) != s {
			return nil, al.Reject(al.Invalid)
		}
		same = strong && date == t.Unix()
	}
	expected := int64(200)
	if same {
		expected = 206
	}
	return al.Inputs{"basis": basis, "matched": same, "expected_status": expected, "status_consistent": expected == status}, nil
}
