package webdata

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebEvidence(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.bind_saved_form_scalar_inputs", al.Ports{"text": al.String, "method": al.String, "path": al.String, "body": al.String}, al.Object, bindSavedFormScalars},
		{"http.decode_saved_server_timing", al.Ports{"values": al.Array}, al.Records, decodeSavedServerTiming},
		{"http.normalize_saved_date_window", al.Ports{"date": al.Array, "expires": al.Array, "last_modified": al.Array}, al.Object, normalizeSavedDateWindow},
		{"html.project_selected_link_records", al.Ports{"html": al.String, "selector": al.String}, al.Records, projectSavedSelectedLinks},
		{"html.project_form_button_labels", al.Ports{"html": al.String, "form_id": al.String}, al.Records, projectSavedButtonLabels},
		{"xml.group_leaf_text_by_qualified_attribute", al.Ports{"text": al.String, "element": al.Object, "attribute": al.Object}, al.Records, groupSavedXMLLeafText},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func bindSavedFormScalars(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, e := projectSavedFormFields(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"]})
	if e != nil {
		return nil, e
	}
	rules := map[string]al.Inputs{}
	for _, x := range v.([]any) {
		r := x.(al.Inputs)
		rules[r["name"].(string)] = r
	}
	parsed, e := urlDataQueryPairs(al.Inputs{"query": in["body"]})
	if e != nil {
		return nil, e
	}
	out := al.Inputs{}
	for _, x := range parsed.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := x.(al.Inputs)
		k, s := p["key"].(string), p["value"].(string)
		r, ok := rules[k]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, seen := out[k]; seen {
			return nil, al.Reject(al.Conflict)
		}
		switch r["kind"] {
		case "string":
			out[k] = s
		case "boolean":
			if s != "true" && s != "false" {
				return nil, al.Reject(al.Invalid)
			}
			out[k] = s == "true"
		case "int64":
			n, e := strconv.ParseInt(s, 10, 64)
			if e != nil || strconv.FormatInt(n, 10) != s {
				return nil, al.Reject(al.Invalid)
			}
			out[k] = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	for k, r := range rules {
		if _, exists := out[k]; !exists && r["required"] == true {
			return nil, al.Reject(al.Unavailable)
		}
	}
	return out, nil
}
func timingMicros(s string) (int64, error) {
	a, b, dot := strings.Cut(s, ".")
	if a == "" || len(b) > 3 || dot && b == "" {
		return 0, al.Reject(al.Invalid)
	}
	for _, x := range []string{a, b} {
		for i := 0; i < len(x); i++ {
			if x[i] < '0' || x[i] > '9' {
				return 0, al.Reject(al.Invalid)
			}
		}
	}
	n, e := strconv.ParseInt(a, 10, 64)
	if e != nil {
		return 0, al.Reject(al.Limit)
	}
	f, _ := strconv.ParseInt(b+strings.Repeat("0", 3-len(b)), 10, 64)
	if n > (math.MaxInt64-f)/1000 {
		return 0, al.Reject(al.Limit)
	}
	return n*1000 + f, nil
}
func decodeSavedServerTiming(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["values"].([]any)
	if len(values) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	bytes := 0
	for _, raw := range values {
		s, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for i := 0; i < len(s); i++ {
			b := s[i]
			if b != '\t' && (b < ' ' || b > '~') {
				return nil, al.Reject(al.Invalid)
			}
		}
		p := skipCacheOWS(s, 0)
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(out) == 64 {
				return nil, al.Reject(al.Limit)
			}
			k := scanCacheToken(s, p)
			if k == p {
				return nil, al.Reject(al.Invalid)
			}
			name := s[p:k]
			if len(name) > 64 {
				return nil, al.Reject(al.Limit)
			}
			p = skipCacheOWS(s, k)
			var dur any
			hasDesc := false
			for p < len(s) && s[p] == ';' {
				p = skipCacheOWS(s, p+1)
				k = scanCacheToken(s, p)
				if k == p || k == len(s) || s[k] != '=' {
					return nil, al.Reject(al.Invalid)
				}
				key := s[p:k]
				p = k + 1
				quoted := p < len(s) && s[p] == '"'
				var val string
				if quoted {
					var ok bool
					val, p, ok = scanCacheQuoted(s, p)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
				} else {
					k = scanCacheToken(s, p)
					if k == p {
						return nil, al.Reject(al.Invalid)
					}
					val = s[p:k]
					p = k
				}
				switch key {
				case "dur":
					if quoted {
						return nil, al.Reject(al.Invalid)
					}
					if dur != nil {
						return nil, al.Reject(al.Conflict)
					}
					n, e := timingMicros(val)
					if e != nil {
						return nil, e
					}
					dur = n
				case "desc":
					if hasDesc {
						return nil, al.Reject(al.Conflict)
					}
					hasDesc = true
				default:
					return nil, al.Reject(al.Invalid)
				}
				p = skipCacheOWS(s, p)
			}
			out = append(out, al.Inputs{"name": name, "duration_microseconds": dur, "description_present": hasDesc})
			if p == len(s) {
				break
			}
			if s[p] != ',' {
				return nil, al.Reject(al.Invalid)
			}
			p = skipCacheOWS(s, p+1)
		}
	}
	return out, nil
}
func normalizeSavedDateWindow(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parse := func(a []any) (any, error) {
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
		t, e := time.Parse(retryAfterIMF, s)
		if e != nil || t.Year() < 1900 || t.Format(retryAfterIMF) != s {
			return nil, al.Reject(al.Invalid)
		}
		return t.Unix(), nil
	}
	a, e := parse(in["date"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := parse(in["expires"].([]any))
	if e != nil {
		return nil, e
	}
	c, e := parse(in["last_modified"].([]any))
	if e != nil {
		return nil, e
	}
	var delta, age any
	if a != nil && b != nil {
		delta = b.(int64) - a.(int64)
	}
	if a != nil && c != nil {
		age = a.(int64) - c.(int64)
	}
	return al.Inputs{"date_unix": a, "expires_unix": b, "last_modified_unix": c, "expires_minus_date_seconds": delta, "date_minus_last_modified_seconds": age}, nil
}

func projectSavedSelectedLinks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, e := htmlSelectElements(ctx, in["html"].(string), in["selector"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	total := 0
	for i, x := range v.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := x.(al.Inputs)
		if r["tag"] != "a" {
			return nil, al.Reject(al.Invalid)
		}
		a := r["attributes"].(al.Inputs)
		target, exists := a["href"].(string)
		if !exists || strings.TrimSpace(target) == "" || strings.ContainsAny(target, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		text := r["text"].(string)
		total += len(target) + len(text)
		if len(target) > 2048 || total > 65536 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "href": target, "text": text})
	}
	return out, nil
}
func projectSavedButtonLabels(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	id := in["form_id"].(string)
	if id == "" || len(id) > 256 || !utf8.ValidString(id) || strings.ContainsAny(id, " \t\r\n\f\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	var form *html.Node
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type == html.ElementNode && htmlDocAttr(n, "id") == id {
			if form != nil {
				return false, al.Reject(al.Conflict)
			}
			form = n
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if form == nil {
		return nil, al.Reject(al.Unavailable)
	}
	if !htmlDocIs(form, "form") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(form, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "form") {
			return false, nil
		}
		if !htmlDocIs(n, "button") {
			return true, nil
		}
		a := selectAttrs(n)
		if _, reassigned := a["form"]; reassigned {
			return false, nil
		}
		var kind any
		if raw, ok := a["type"]; ok {
			kind = formInventoryDeclaredType("button", raw)
		}
		label, e := htmlDocText(n)
		if e != nil {
			return false, e
		}
		bytes += len(label)
		if len(out) == 128 || bytes > 65536 {
			return false, al.Reject(al.Limit)
		}
		_, disabled := a["disabled"]
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "label": label, "declared_type": kind, "disabled_attribute": disabled})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func groupSavedXMLLeafText(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	elem, e := xmlQueryName(in["element"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	attr, e := xmlQueryName(in["attribute"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	index := map[string]al.Inputs{}
	out := []any{}
	bytes, total := 0, 0
	var walk func(*xn) error
	walk = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == elem {
			if len(n.kids) != 0 {
				return al.Reject(al.Invalid)
			}
			key := ""
			found := false
			for _, a := range n.a {
				if a.Name == attr {
					found = true
					key = a.Value
					break
				}
			}
			if !found || key == "" {
				return al.Reject(al.Invalid)
			}
			if len(key) > 512 || n.text.Len() > 8192 || total == 256 {
				return al.Reject(al.Limit)
			}
			total++
			bytes += n.text.Len()
			r := index[key]
			if r == nil {
				if len(out) == 128 {
					return al.Reject(al.Limit)
				}
				bytes += len(key)
				r = al.Inputs{"key": key, "texts": []any{}}
				index[key] = r
				out = append(out, r)
			}
			if bytes > 65536 {
				return al.Reject(al.Limit)
			}
			r["texts"] = append(r["texts"].([]any), n.text.String())
		}
		for _, k := range n.kids {
			if e := walk(k); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root); e != nil {
		return nil, e
	}
	return out, nil
}
