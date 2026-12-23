package webdata

import (
	"context"
	"encoding/xml"
	"io"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebObservations(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.audit_saved_scalar_response_header_inputs", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String, "observations": al.Records}, al.Object, auditSavedScalarHeaders},
		{"http.decode_saved_cache_status", al.Ports{"values": al.Array}, al.Records, decodeSavedCacheStatus},
		{"xml.project_namespace_declaration_scopes", al.Ports{"text": al.String}, al.Records, projectSavedNamespaceScopes},
		{"html.project_resource_declarations", al.Ports{"html": al.String}, al.Records, projectSavedResources},
		{"html.project_image_map_regions", al.Ports{"html": al.String, "name": al.String}, al.Records, projectSavedMapRegions},
		{"http.compare_saved_header_occurrence_profiles", al.Ports{"before": al.String, "after": al.String}, al.Object, compareSavedHeaderProfiles},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func auditSavedScalarHeaders(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, e := compileSavedHeaderRules(ctx, in)
	if e != nil {
		return nil, e
	}
	rules := map[string]al.Inputs{}
	for _, x := range v.([]any) {
		r := x.(al.Inputs)
		rules[r["name"].(string)] = r
	}
	rows := in["observations"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	present := map[string]bool{}
	invalid, unknown, valid := int64(0), int64(0), int64(0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, ok := raw.(al.Inputs)
		if !ok || len(x) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		key, a := x["name"].(string)
		s, b := x["value"].(string)
		if !a || !b || key == "" || len(key) > 128 || scanCacheToken(key, 0) != len(key) {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 1024 {
			return nil, al.Reject(al.Limit)
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c != '\t' && (c < ' ' || c > '~') {
				return nil, al.Reject(al.Invalid)
			}
		}
		k := strings.ToLower(key)
		if present[k] {
			return nil, al.Reject(al.Conflict)
		}
		present[k] = true
		r, ok := rules[k]
		if !ok {
			unknown++
			continue
		}
		matches := true
		switch r["kind"] {
		case "boolean":
			matches = s == "true" || s == "false"
		case "int64":
			n, e := strconv.ParseInt(s, 10, 64)
			matches = e == nil && strconv.FormatInt(n, 10) == s
		}
		if matches {
			valid++
		} else {
			invalid++
		}
	}
	missing := int64(0)
	for k, r := range rules {
		if r["required"] == true && !present[k] {
			missing++
		}
	}
	return al.Inputs{"valid_declared": valid, "invalid_declared": invalid, "unlisted_names": unknown, "missing_required": missing, "consistent": invalid == 0 && missing == 0}, nil
}
func decodeSavedCacheStatus(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	fields := in["values"].([]any)
	if len(fields) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	bytes := 0
	for _, x := range fields {
		s, ok := x.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for i := 0; i < len(s); i++ {
			if c := s[i]; c != '\t' && (c < ' ' || c > '~') {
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
			if p < len(s) && s[p] == '"' {
				n, q, ok := scanCacheQuoted(s, p)
				if !ok || n == "" {
					return nil, al.Reject(al.Invalid)
				}
				p = q
			} else {
				k := scanCacheToken(s, p)
				if k == p {
					return nil, al.Reject(al.Invalid)
				}
				p = k
			}
			p = skipCacheOWS(s, p)
			m := al.Inputs{"ordinal": int64(len(out) + 1), "hit": false, "forward": nil, "ttl_seconds": nil, "stored": false, "collapsed": false, "detail_present": false}
			seen := map[string]bool{}
			for p < len(s) && s[p] == ';' {
				p = skipCacheOWS(s, p+1)
				k := scanCacheToken(s, p)
				if k == p {
					return nil, al.Reject(al.Invalid)
				}
				key := s[p:k]
				p = k
				if seen[key] {
					return nil, al.Reject(al.Conflict)
				}
				seen[key] = true
				has := p < len(s) && s[p] == '='
				quoted := false
				val := ""
				if has {
					p++
					if p < len(s) && s[p] == '"' {
						var ok bool
						quoted = true
						val, p, ok = scanCacheQuoted(s, p)
						if !ok {
							return nil, al.Reject(al.Invalid)
						}
					} else if p+1 < len(s) && s[p] == '?' && (s[p+1] == '0' || s[p+1] == '1') {
						val = s[p : p+2]
						p += 2
					} else {
						k := scanCacheToken(s, p)
						if k == p {
							return nil, al.Reject(al.Invalid)
						}
						val = s[p:k]
						p = k
					}
				}
				switch key {
				case "hit", "stored", "collapsed":
					if quoted || has && (val != "?0" && val != "?1") {
						return nil, al.Reject(al.Invalid)
					}
					m[key] = !has || val == "?1"
				case "fwd":
					if !has || quoted {
						return nil, al.Reject(al.Invalid)
					}
					switch val {
					case "bypass", "method", "uri-miss", "vary-miss", "miss", "request", "stale", "partial":
						m["forward"] = val
					default:
						return nil, al.Reject(al.Invalid)
					}
				case "ttl":
					n, e := strconv.ParseInt(val, 10, 64)
					if !has || quoted || e != nil || strconv.FormatInt(n, 10) != val {
						return nil, al.Reject(al.Invalid)
					}
					m["ttl_seconds"] = n
				case "detail":
					if !quoted || val == "" {
						return nil, al.Reject(al.Invalid)
					}
					m["detail_present"] = true
				default:
					return nil, al.Reject(al.Invalid)
				}
				p = skipCacheOWS(s, p)
			}
			if m["hit"] == true && m["forward"] != nil {
				return nil, al.Reject(al.Conflict)
			}
			out = append(out, m)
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
func projectSavedNamespaceScopes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s := in["text"].(string)
	if len(s) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	if _, e := parseBoundedXMLProfileContext(ctx, s, true, false); e != nil {
		return nil, e
	}
	dec := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(s, "\ufeff")))
	out := []any{}
	ordinal := int64(0)
	bytes := 0
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, e := dec.RawToken()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := x.(xml.StartElement)
		if !ok {
			continue
		}
		ordinal++
		for _, a := range n.Attr {
			p, decl := declaration(a.Name)
			if !decl {
				continue
			}
			bytes += len(p) + len(a.Value)
			if len(out) == 256 || len(p) > 256 || len(a.Value) > 2048 || bytes > 65536 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"element_ordinal": ordinal, "prefix": p, "namespace": a.Value, "clears_default": p == "" && a.Value == ""})
		}
	}
	return out, nil
}
func projectSavedResources(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		if htmlDocSkip(n) && !htmlDocIs(n, "script") {
			return false, nil
		}
		a := selectAttrs(n)
		kind, target := "", ""
		switch n.Data {
		case "script":
			if v, ok := a["src"]; ok {
				target, kind = v, "script"
			} else {
				return false, nil
			}
		case "link":
			found := false
			for _, t := range strings.FieldsFunc(a["rel"], func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
				if strings.EqualFold(t, "stylesheet") {
					found = true
				}
			}
			if !found {
				return true, nil
			}
			kind, target = "stylesheet", a["href"]
		default:
			return true, nil
		}
		if target == "" || strings.ContainsAny(target, "\x00\r\n\uFFFD") {
			return false, al.Reject(al.Invalid)
		}
		if len(out) == 128 || len(target) > 2048 {
			return false, al.Reject(al.Limit)
		}
		var media, typ any
		for _, k := range []string{"media", "type"} {
			if s, has := a[k]; has {
				if len(s) > 256 {
					return false, al.Reject(al.Limit)
				}
				bytes += len(s)
				if k == "media" {
					media = s
				} else {
					typ = s
				}
			}
		}
		bytes += len(target)
		if bytes > 65536 {
			return false, al.Reject(al.Limit)
		}
		_, async := a["async"]
		_, deferAttr := a["defer"]
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "kind": kind, "target": target, "media": media, "declared_type": typ, "async_attribute": kind == "script" && async, "defer_attribute": kind == "script" && deferAttr})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedMapRegions(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	key := in["name"].(string)
	if key == "" || len(key) > 256 || strings.ContainsAny(key, " \t\r\n\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	var target *html.Node
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if htmlDocIs(n, "map") && htmlDocAttr(n, "name") == key {
			if target != nil {
				return false, al.Reject(al.Conflict)
			}
			target = n
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if target == nil {
		return nil, al.Reject(al.Unavailable)
	}
	out := []any{}
	for n := target.FirstChild; n != nil; n = n.NextSibling {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !htmlDocIs(n, "area") {
			continue
		}
		if len(out) == 128 {
			return nil, al.Reject(al.Limit)
		}
		a := selectAttrs(n)
		shape := strings.ToLower(a["shape"])
		raw := a["coords"]
		if len(raw) > 1024 {
			return nil, al.Reject(al.Limit)
		}
		coords := []any{}
		if raw != "" {
			for part := range strings.SplitSeq(raw, ",") {
				s := strings.Trim(part, " \t")
				x, e := strconv.ParseInt(s, 10, 64)
				if e != nil || strconv.FormatInt(x, 10) != s {
					return nil, al.Reject(al.Invalid)
				}
				if len(coords) == 64 {
					return nil, al.Reject(al.Limit)
				}
				coords = append(coords, x)
			}
		}
		switch shape {
		case "rect":
			if len(coords) != 4 || coords[0].(int64) >= coords[2].(int64) || coords[1].(int64) >= coords[3].(int64) {
				return nil, al.Reject(al.Invalid)
			}
		case "circle":
			if len(coords) != 3 || coords[2].(int64) <= 0 {
				return nil, al.Reject(al.Invalid)
			}
		case "poly":
			if len(coords) < 6 || len(coords)%2 != 0 {
				return nil, al.Reject(al.Invalid)
			}
		case "default":
			if len(coords) != 0 {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		label, e := savedAuthoredLabel(a, "alt")
		if e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "shape": shape, "coordinates": coords, "authored_alt": label})
	}
	return out, nil
}
func compareSavedHeaderProfiles(ctx context.Context, in al.Inputs) (any, error) {
	a, e := decodeSavedHeaderOccurrences(ctx, al.Inputs{"text": in["before"]})
	if e != nil {
		return nil, e
	}
	b, e := decodeSavedHeaderOccurrences(ctx, al.Inputs{"text": in["after"]})
	if e != nil {
		return nil, e
	}
	left, right := map[string]int64{}, map[string]int64{}
	for _, x := range a.([]any) {
		r := x.(al.Inputs)
		left[r["name"].(string)] = r["occurrences"].(int64)
	}
	for _, x := range b.([]any) {
		r := x.(al.Inputs)
		right[r["name"].(string)] = r["occurrences"].(int64)
	}
	added, removed, changed := []any{}, []any{}, []any{}
	for _, x := range a.([]any) {
		r := x.(al.Inputs)
		k := r["name"].(string)
		n := left[k]
		if right[k] == 0 {
			removed = append(removed, k)
		} else if right[k] != n {
			changed = append(changed, al.Inputs{"name": k, "before": n, "after": right[k]})
		}
	}
	for _, x := range b.([]any) {
		r := x.(al.Inputs)
		k := r["name"].(string)
		if left[k] == 0 {
			added = append(added, k)
		}
	}
	return al.Inputs{"added": added, "removed": removed, "changed_counts": changed, "same_profile": len(added)+len(removed)+len(changed) == 0}, nil
}
