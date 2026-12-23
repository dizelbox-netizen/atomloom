package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebNormalization(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.compile_closed_scalar_body_rule", al.Ports{"text": al.String, "method": al.String, "path": al.String, "body": al.String}, al.Object, compileLocalOpenAPIBody},
		{"html.extract_ordered_list_tree", al.Ports{"html": al.String}, al.Records, extractLocalOrderedItems},
		{"html.project_picture_source_sets", al.Ports{"html": al.String}, al.Records, projectLocalPictureSets},
		{"xml.project_relative_leaf_paths", al.Ports{"text": al.String, "parent": al.Object, "columns": al.Records}, al.Records, projectLocalXMLPaths},
		{"http.resolve_saved_byte_range_request", al.Ports{"values": al.Array, "complete_length": al.Int}, al.Object, resolveLocalByteRequest},
		{"http.reconcile_saved_cache_age", al.Ports{"clock": al.Object}, al.Object, reconcileLocalCacheAge},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func compileLocalOpenAPIBody(ctx context.Context, in al.Inputs) (any, error) {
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
	bodyKey := in["body"].(string)
	var body any
	if bodyKey == "request" {
		body = op["requestBody"]
	} else {
		if len(bodyKey) != 3 || bodyKey[0] < '1' || bodyKey[0] > '5' || bodyKey[1] < '0' || bodyKey[1] > '9' || bodyKey[2] < '0' || bodyKey[2] > '9' {
			return nil, al.Reject(al.Invalid)
		}
		responses, ok := op["responses"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		body = responses[bodyKey]
	}
	b, ok := body.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if _, ref := b["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	content, ok := b["content"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(content) > 64 {
		return nil, al.Reject(al.Limit)
	}
	media, ok := content["application/json"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	schema, ok := media["schema"].(al.Inputs)
	if !ok || schema["type"] != "object" || schema["additionalProperties"] != false {
		return nil, al.Reject(al.Invalid)
	}
	for k := range schema {
		if k != "type" && k != "additionalProperties" && k != "properties" && k != "required" {
			return nil, al.Reject(al.Invalid)
		}
	}
	props, ok := schema["properties"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(props) > 128 {
		return nil, al.Reject(al.Limit)
	}
	fields := al.Inputs{}
	for name, raw := range props {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(name) > 256 {
			return nil, al.Reject(al.Limit)
		}
		if !utf8.ValidString(name) || strings.ContainsAny(name, "\x00\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		rule, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		var t string
		switch rule["type"] {
		case "string":
			t = "string"
		case "boolean":
			t = "bool"
		case "integer":
			if rule["format"] != "int64" || len(rule) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			t = "int64"
		case "null":
			t = "null"
		default:
			return nil, al.Reject(al.Invalid)
		}
		if t != "int64" && len(rule) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		fields[name] = al.Inputs{"type": t}
	}
	required := []any{}
	if raw, exists := schema["required"]; exists {
		values, ok := raw.([]any)
		if !ok || len(values) > len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		seen := map[string]bool{}
		for _, v := range values {
			k, ok := v.(string)
			if !ok || seen[k] || fields[k] == nil {
				return nil, al.Reject(al.Invalid)
			}
			seen[k] = true
			required = append(required, k)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"type": "object", "fields": fields, "required": required, "allow_extra": false}, nil
}

func extractLocalOrderedItems(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	var walk func(*html.Node, any, int) error
	out := []any{}
	used := 0
	walk = func(n *html.Node, owner any, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth > htmlSelectMaxDepth {
			return al.Reject(al.Limit)
		}
		if htmlDocSkip(n) {
			return nil
		}
		if htmlDocIs(n, "li") && n.Parent != nil && htmlDocIs(n.Parent, "ol") {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			label := strings.Builder{}
			if e := htmlDocVisit(n, func(x *html.Node) (bool, error) {
				if ctx.Err() != nil {
					return false, al.Reject(al.Canceled)
				}
				if htmlDocSkip(x) || htmlDocIs(x, "ol") || htmlDocIs(x, "ul") || htmlDocIs(x, "menu") {
					return false, nil
				}
				if x.Type == html.TextNode {
					if len(x.Data) > 8192-label.Len() {
						return false, al.Reject(al.Limit)
					}
					label.WriteString(x.Data)
				}
				return true, nil
			}); e != nil {
				return e
			}
			text := strings.Join(strings.Fields(label.String()), " ")
			used += len(text)
			if used > 65536 {
				return al.Reject(al.Limit)
			}
			ord := int64(len(out) + 1)
			out = append(out, al.Inputs{"ordinal": ord, "parent_item": owner, "text": text})
			owner = ord
		}
		if htmlDocIs(n, "ul") || htmlDocIs(n, "menu") {
			owner = nil
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			if e := walk(k, owner, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, nil, 0); e != nil {
		return nil, e
	}
	return out, nil
}
func projectLocalPictureSets(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	addAttrs := func(n *html.Node, names ...string) (al.Inputs, error) {
		a := selectAttrs(n)
		r := al.Inputs{}
		for _, k := range names {
			v, ok := a[k]
			if !ok {
				r[k] = nil
				continue
			}
			if len(v) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			if strings.ContainsAny(v, "\x00\uFFFD") {
				return nil, al.Reject(al.Invalid)
			}
			bytes += len(v)
			if bytes > 128<<10 {
				return nil, al.Reject(al.Limit)
			}
			r[k] = v
		}
		return r, nil
	}
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "picture") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		sources := []any{}
		var fallback any
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			switch {
			case htmlDocIs(x, "source"):
				if fallback != nil {
					return false, al.Reject(al.Invalid)
				}
				if len(sources) == 32 {
					return false, al.Reject(al.Limit)
				}
				r, e := addAttrs(x, "srcset", "sizes", "type", "media")
				if e != nil {
					return false, e
				}
				sources = append(sources, r)
			case htmlDocIs(x, "img"):
				if fallback != nil {
					return false, al.Reject(al.Conflict)
				}
				r, e := addAttrs(x, "src", "srcset", "sizes")
				if e != nil {
					return false, e
				}
				fallback = r
			case x.Type == html.CommentNode || x.Type == html.TextNode && strings.TrimSpace(x.Data) == "":
			default:
				return false, al.Reject(al.Invalid)
			}
		}
		if fallback == nil {
			return false, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"sources": sources, "fallback": fallback})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectLocalXMLPaths(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parent, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	raw := in["columns"].([]any)
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	type binding struct {
		dst  string
		path []xml.Name
	}
	paths := []binding{}
	seen := map[string]bool{}
	for _, x := range raw {
		o, ok := x.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		dst, ok := o["output"].(string)
		if !ok || dst == "" || len(dst) > 64 || !utf8.ValidString(dst) || strings.ContainsAny(dst, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		if seen[dst] {
			return nil, al.Reject(al.Conflict)
		}
		seen[dst] = true
		p, ok := o["path"].([]any)
		if !ok || len(p) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(p) > 8 {
			return nil, al.Reject(al.Limit)
		}
		b := binding{dst: dst}
		for _, q := range p {
			m, ok := q.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			name, e := xmlQueryName(m)
			if e != nil {
				return nil, e
			}
			b.path = append(b.path, name)
		}
		paths = append(paths, b)
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	wireBytes, visits := 2, 0
	var visit func(*xn) error
	visit = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == parent {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			r := al.Inputs{}
			for _, b := range paths {
				node := n
				for _, step := range b.path {
					var next *xn
					for _, c := range node.kids {
						visits++
						if visits > 65536 {
							return al.Reject(al.Limit)
						}
						if c.name == step {
							if next != nil {
								return al.Reject(al.Conflict)
							}
							next = c
						}
					}
					node = next
					if node == nil {
						break
					}
				}
				r[b.dst] = nil
				if node != nil {
					if len(node.kids) != 0 {
						return al.Reject(al.Invalid)
					}
					if node.text.Len() > 8192 {
						return al.Reject(al.Limit)
					}
					r[b.dst] = node.text.String()
				}
			}
			b, e := json.Marshal(r)
			if e != nil {
				return al.Reject(al.Invalid)
			}
			wireBytes += len(b) + 1
			if wireBytes > 256<<10 {
				return al.Reject(al.Limit)
			}
			out = append(out, r)
		}
		for _, c := range n.kids {
			if e := visit(c); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(root); e != nil {
		return nil, e
	}
	return out, nil
}
func resolveLocalByteRequest(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	total := in["complete_length"].(int64)
	v := in["values"].([]any)
	if total < 0 || len(v) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := v[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	s, ok := strings.CutPrefix(strings.Trim(raw, " \t"), "bytes=")
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	a, b, ok := strings.Cut(s, "-")
	if !ok || a == "" && b == "" {
		return nil, al.Reject(al.Invalid)
	}
	parse := func(s string) (int64, error) {
		if s == "" {
			return 0, nil
		}
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return 0, al.Reject(al.Invalid)
			}
		}
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil {
			return 0, al.Reject(al.Limit)
		}
		return n, nil
	}
	x, e := parse(a)
	if e != nil {
		return nil, e
	}
	y, e := parse(b)
	if e != nil {
		return nil, e
	}
	if a != "" && b != "" && x > y {
		return nil, al.Reject(al.Invalid)
	}
	nope := al.Inputs{"satisfiable": false, "start": nil, "end_exclusive": nil, "byte_count": int64(0)}
	if total == 0 || a == "" && y == 0 || a != "" && x >= total {
		return nope, nil
	}
	start, end := x, total
	if a == "" {
		start = total - min(total, y)
	} else if b != "" && y < total-1 {
		end = y + 1
	}
	return al.Inputs{"satisfiable": true, "start": start, "end_exclusive": end, "byte_count": end - start}, nil
}
func reconcileLocalCacheAge(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m := in["clock"].(al.Inputs)
	if len(m) != 5 {
		return nil, al.Reject(al.Invalid)
	}
	sent, a := m["sent"].(int64)
	received, b := m["received"].(int64)
	asof, c := m["as_of"].(int64)
	age, d := m["age"].(int64)
	date, has := m["date"]
	if !a || !b || !c || !d || !has || sent < 0 || received < sent || asof < received || age < 0 {
		return nil, al.Reject(al.Invalid)
	}
	var apparent any
	ap := int64(0)
	if date != nil {
		x, ok := date.(int64)
		if !ok || x < 0 {
			return nil, al.Reject(al.Invalid)
		}
		ap = max(0, received-x)
		apparent = ap
	}
	delay, resident := received-sent, asof-received
	if age > math.MaxInt64-delay {
		return nil, al.Reject(al.Limit)
	}
	corrected := max(ap, age+delay)
	if corrected > math.MaxInt64-resident {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"apparent_age": apparent, "response_delay": delay, "resident_time": resident, "corrected_initial_age": corrected, "current_age": corrected + resident}, nil
}
