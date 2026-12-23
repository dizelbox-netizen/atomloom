package webdata

import (
	"context"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebComparisons(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"http.decode_saved_priority_metadata", al.Ports{"values": al.Array}, al.Object, decodeSavedPriority},
		{"http.compare_saved_vary_dimensions", al.Ports{"dimensions": al.Array, "before": al.Object, "after": al.Object}, al.Object, compareSavedVaryDimensions},
		{"html.project_form_scalar_constraints", al.Ports{"html": al.String, "form_id": al.String}, al.Records, projectSavedScalarConstraints},
		{"html.project_authored_labelledby_text", al.Ports{"html": al.String, "id": al.String}, al.Records, projectSavedLabelledby},
		{"xml.project_inherited_language_records", al.Ports{"text": al.String, "target": al.Object}, al.Records, projectSavedLanguageInheritance},
		{"openapi.audit_saved_response_media_profile", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status": al.Int, "content_type": al.Array, "body_present": al.Bool}, al.Object, auditSavedResponseMediaProfile},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func decodeSavedPriority(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["values"].([]any)
	if len(rows) > 4 {
		return nil, al.Reject(al.Limit)
	}
	var urgency, incremental any
	bytes := 0
	for _, x := range rows {
		raw, ok := x.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > 512-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(raw)
		for part := range strings.SplitSeq(raw, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k, v, eq := strings.Cut(strings.Trim(part, " \t"), "=")
			switch k {
			case "u":
				if urgency != nil {
					return nil, al.Reject(al.Conflict)
				}
				if !eq || len(v) != 1 || v[0] < '0' || v[0] > '7' {
					return nil, al.Reject(al.Invalid)
				}
				urgency = int64(v[0] - '0')
			case "i":
				if incremental != nil {
					return nil, al.Reject(al.Conflict)
				}
				if eq && v != "?0" && v != "?1" {
					return nil, al.Reject(al.Invalid)
				}
				incremental = !eq || v == "?1"
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return al.Inputs{"urgency": urgency, "incremental": incremental}, nil
}

func compareSavedVaryDimensions(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	valid := func(v any) (string, error) {
		s, ok := v.(string)
		if !ok || s == "" || s == "*" || len(s) > 128 || scanCacheToken(s, 0) != len(s) {
			return "", al.Reject(al.Invalid)
		}
		return strings.ToLower(s), nil
	}
	dimensions := in["dimensions"].([]any)
	if len(dimensions) > 64 {
		return nil, al.Reject(al.Limit)
	}
	dim := map[string]bool{}
	for _, x := range dimensions {
		n, e := valid(x)
		if e != nil {
			return nil, e
		}
		if dim[n] {
			return nil, al.Reject(al.Conflict)
		}
		dim[n] = true
	}
	normalize := func(raw al.Inputs) (map[string][]string, error) {
		if len(raw) > 64 {
			return nil, al.Reject(al.Limit)
		}
		out := map[string][]string{}
		total := 0
		for key, v := range raw {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			n, e := valid(key)
			if e != nil {
				return nil, e
			}
			if !dim[n] {
				return nil, al.Reject(al.Invalid)
			}
			if _, seen := out[n]; seen {
				return nil, al.Reject(al.Conflict)
			}
			a, ok := v.([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(a) > 32 {
				return nil, al.Reject(al.Limit)
			}
			values := []string{}
			for _, x := range a {
				s, ok := x.(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				total += len(s)
				if len(s) > 1024 || total > 4096 {
					return nil, al.Reject(al.Limit)
				}
				for i := 0; i < len(s); i++ {
					c := s[i]
					if c != '\t' && (c < ' ' || c > '~') {
						return nil, al.Reject(al.Invalid)
					}
				}
				values = append(values, s)
			}
			out[n] = values
		}
		return out, nil
	}
	a, e := normalize(in["before"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	b, e := normalize(in["after"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	missing, changed, same, absent := int64(0), int64(0), int64(0), int64(0)
	for k := range dim {
		x, l := a[k]
		y, r := b[k]
		switch {
		case !l && !r:
			absent++
		case !l || !r:
			missing++
		case slices.Equal(x, y):
			same++
		default:
			changed++
		}
	}
	return al.Inputs{"same_present": same, "different_present": changed, "one_absent": missing, "both_absent": absent, "equivalent": missing == 0 && changed == 0}, nil
}
func savedUniqueBrowserElement(ctx context.Context, doc *html.Node, id string) (*html.Node, error) {
	if id == "" || len(id) > 256 || !utf8.ValidString(id) || strings.ContainsAny(id, " \t\r\n\f\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	var hit *html.Node
	e := htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type == html.ElementNode && htmlDocAttr(n, "id") == id {
			if hit != nil {
				return false, al.Reject(al.Conflict)
			}
			hit = n
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if hit == nil {
		return nil, al.Reject(al.Unavailable)
	}
	return hit, nil
}
func projectSavedScalarConstraints(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	form, e := savedUniqueBrowserElement(ctx, doc, in["form_id"].(string))
	if e != nil {
		return nil, e
	}
	if !htmlDocIs(form, "form") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	e = htmlDocVisit(form, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "form") {
			return false, nil
		}
		if !htmlDocIs(n, "input") {
			return true, nil
		}
		a := selectAttrs(n)
		if _, reassigned := a["form"]; reassigned {
			return false, nil
		}
		kind := strings.ToLower(a["type"])
		if kind != "number" && kind != "range" {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		r := al.Inputs{"ordinal": int64(len(out) + 1), "kind": kind, "min": nil, "max": nil, "step": nil, "step_any": false}
		for _, name := range []string{"min", "max", "step"} {
			s, ok := a[name]
			if !ok {
				continue
			}
			if name == "step" && s == "any" {
				r["step_any"] = true
				continue
			}
			if len(s) > 20 {
				return false, al.Reject(al.Limit)
			}
			k, e := strconv.ParseInt(s, 10, 64)
			if e != nil || strconv.FormatInt(k, 10) != s || name == "step" && k <= 0 {
				return false, al.Reject(al.Invalid)
			}
			r[name] = k
		}
		if lo, ok := r["min"].(int64); ok {
			if hi, ok := r["max"].(int64); ok && lo > hi {
				return false, al.Reject(al.Invalid)
			}
		}
		out = append(out, r)
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedLabelledby(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	target, e := savedUniqueBrowserElement(ctx, doc, in["id"].(string))
	if e != nil {
		return nil, e
	}
	raw := htmlDocAttr(target, "aria-labelledby")
	if len(raw) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	names := strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) })
	if len(names) > 32 {
		return nil, al.Reject(al.Limit)
	}
	hits := map[string]*html.Node{}
	for _, s := range names {
		if _, seen := hits[s]; seen {
			return nil, al.Reject(al.Conflict)
		}
		hits[s] = nil
	}
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if n.Type == html.ElementNode {
			s := htmlDocAttr(n, "id")
			if prev, expected := hits[s]; expected {
				if prev != nil {
					return false, al.Reject(al.Conflict)
				}
				hits[s] = n
			}
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	for i, k := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := hits[k]
		if n == nil || n == target {
			return nil, al.Reject(al.Invalid)
		}
		s, e := htmlDocText(n)
		if e != nil {
			return nil, e
		}
		bytes += len(s)
		if bytes > 32768 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(i + 1), "text": s})
	}
	return out, nil
}
func projectSavedLanguageInheritance(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	target, e := xmlQueryName(in["target"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	lang := xml.Name{Space: "http://www.w3.org/XML/1998/namespace", Local: "lang"}
	out := []any{}
	ordinal := int64(0)
	bytes := 0
	var walk func(*xn, any, any) error
	walk = func(n *xn, value, source any) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		ordinal++
		own := ordinal
		for _, a := range n.a {
			if a.Name == lang {
				if len(a.Value) > 128 {
					return al.Reject(al.Limit)
				}
				if strings.ContainsRune(a.Value, '\uFFFD') {
					return al.Reject(al.Invalid)
				}
				source = own
				if a.Value == "" {
					value = nil
				} else {
					value = a.Value
				}
			}
		}
		if n.name == target {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			if s, ok := value.(string); ok {
				bytes += len(s)
				if bytes > 16384 {
					return al.Reject(al.Limit)
				}
			}
			out = append(out, al.Inputs{"element_ordinal": own, "language": value, "source_ordinal": source})
		}
		for _, c := range n.kids {
			if e := walk(c, value, source); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(root, nil, nil); e != nil {
		return nil, e
	}
	return out, nil
}
func auditSavedResponseMediaProfile(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	selected, e := resolveLocalStatusSelector(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "status": in["status"]})
	if e != nil {
		return nil, e
	}
	r := selected.(al.Inputs)
	choice := r["selector"]
	declared := []any{}
	if choice != nil {
		m, e := projectDeclaredResponseMedia(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "status_selector": choice})
		if e != nil {
			return nil, e
		}
		declared = m.(al.Inputs)["media_types"].([]any)
	}
	body := in["body_present"].(bool)
	supplied := in["content_type"].([]any)
	var allowed any
	if len(supplied) != 0 {
		raw, e := decodeSavedContentType(ctx, supplied)
		if e != nil {
			return nil, e
		}
		actual := raw.(al.Inputs)["media_type"]
		yes := false
		for _, x := range declared {
			if x == actual {
				yes = true
				break
			}
		}
		allowed = yes
	}
	return al.Inputs{"selector": choice, "basis": r["basis"], "body_present": body, "declared_content": len(declared) > 0, "media_matches": allowed, "consistent": choice != nil && (!body || allowed == true)}, nil
}
