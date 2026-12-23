package webdata

import (
	"context"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebMetadata(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_open_graph_images", al.Ports{"html": al.String}, al.Records, projectSavedOGImages},
		{"html.project_head_icon_candidates", al.Ports{"html": al.String}, al.Records, projectSavedHeadIcons},
		{"html.project_authored_refresh_metadata", al.Ports{"html": al.String}, al.Records, projectSavedRefresh},
		{"http.decode_saved_hsts_directives", al.Ports{"values": al.Array}, al.Object, decodeSavedHSTS},
		{"xml.join_leaf_text_by_sibling_key", al.Ports{"text": al.String, "parent": al.Object, "key": al.Object, "value": al.Object}, al.Records, joinSavedSiblingLeaves},
		{"openapi.audit_declared_required_response_headers", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String, "observed_names": al.Array}, al.Object, auditSavedRequiredResponseHeaders},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func visitSavedDirectHead(ctx context.Context, src string, fn func(*html.Node, map[string]string) error) error {
	root, e := boundedCompositionHTML(ctx, src)
	if e != nil {
		return e
	}
	return htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) || htmlDocIs(n, "body") {
			return false, nil
		}
		if n.Type == html.ElementNode && n.Parent != nil && htmlDocIs(n.Parent, "head") {
			if e := fn(n, selectAttrs(n)); e != nil {
				return false, e
			}
		}
		return true, nil
	})
}
func savedMetadataTarget(raw string) (string, error) {
	s := strings.Trim(raw, " \t\r\n\f")
	if s == "" || strings.ContainsAny(s, "\x00\r\n\uFFFD") {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 2048 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func savedMetadataInt(s string) (int64, error) {
	if s == "" {
		return 0, al.Reject(al.Invalid)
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
func projectSavedOGImages(ctx context.Context, in al.Inputs) (any, error) {
	out := []any{}
	var current al.Inputs
	total := 0
	e := visitSavedDirectHead(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "meta" {
			return nil
		}
		prop := a["property"]
		value, has := a["content"]
		switch prop {
		case "og:image", "og:image:url":
			if !has {
				return al.Reject(al.Invalid)
			}
			href, e := savedMetadataTarget(value)
			if e != nil {
				return e
			}
			total += len(href)
			if len(out) == 64 || total > 65536 {
				return al.Reject(al.Limit)
			}
			current = al.Inputs{"href": href, "width": nil, "height": nil, "alt": nil, "media_type": nil}
			out = append(out, current)
		case "og:image:width", "og:image:height", "og:image:alt", "og:image:type":
			if current == nil || !has {
				return al.Reject(al.Invalid)
			}
			key := strings.TrimPrefix(prop, "og:image:")
			if key == "type" {
				key = "media_type"
			}
			if current[key] != nil {
				return al.Reject(al.Conflict)
			}
			switch key {
			case "width", "height":
				k, e := savedMetadataInt(value)
				if e != nil {
					return e
				}
				if k == 0 {
					return al.Reject(al.Invalid)
				}
				current[key] = k
			case "alt":
				total += len(value)
				if len(value) > 8192 || total > 65536 {
					return al.Reject(al.Limit)
				}
				if strings.ContainsAny(value, "\x00\uFFFD") {
					return al.Reject(al.Invalid)
				}
				current[key] = value
			case "media_type":
				r, e := decodeSavedContentType(ctx, []any{value})
				if e != nil {
					return e
				}
				current[key] = r.(al.Inputs)["media_type"]
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedHeadIcons(ctx context.Context, in al.Inputs) (any, error) {
	out := []any{}
	bytes := 0
	e := visitSavedDirectHead(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "link" {
			return nil
		}
		relation := ""
		for _, x := range strings.FieldsFunc(a["rel"], func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
			switch strings.ToLower(x) {
			case "icon", "apple-touch-icon", "mask-icon":
				k := strings.ToLower(x)
				if relation != "" && k != relation {
					return al.Reject(al.Conflict)
				}
				relation = k
			}
		}
		if relation == "" {
			return nil
		}
		href, e := savedMetadataTarget(a["href"])
		if e != nil {
			return e
		}
		bytes += len(href)
		if len(out) == 64 || bytes > 65536 {
			return al.Reject(al.Limit)
		}
		var media any
		if s, ok := a["type"]; ok {
			r, e := decodeSavedContentType(ctx, []any{s})
			if e != nil {
				return e
			}
			media = r.(al.Inputs)["media_type"]
		}
		if len(a["sizes"]) > 512 {
			return al.Reject(al.Limit)
		}
		sizes := []any{}
		seen := map[[2]int64]bool{}
		anySize := false
		for _, s := range strings.FieldsFunc(strings.ToLower(a["sizes"]), func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
			if s == "any" {
				if anySize || len(sizes) > 0 {
					return al.Reject(al.Conflict)
				}
				anySize = true
				continue
			}
			if anySize {
				return al.Reject(al.Conflict)
			}
			w, h, ok := strings.Cut(s, "x")
			if !ok {
				return al.Reject(al.Invalid)
			}
			x, e := savedMetadataInt(w)
			if e != nil {
				return e
			}
			y, e := savedMetadataInt(h)
			if e != nil {
				return e
			}
			if x == 0 || y == 0 {
				return al.Reject(al.Invalid)
			}
			key := [2]int64{x, y}
			if seen[key] {
				return al.Reject(al.Conflict)
			}
			seen[key] = true
			if len(sizes) == 32 {
				return al.Reject(al.Limit)
			}
			sizes = append(sizes, al.Inputs{"width": x, "height": y})
		}
		out = append(out, al.Inputs{"relation": relation, "href": href, "media_type": media, "sizes": sizes, "any_size": anySize})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectSavedRefresh(ctx context.Context, in al.Inputs) (any, error) {
	out := []any{}
	e := visitSavedDirectHead(ctx, in["html"].(string), func(n *html.Node, a map[string]string) error {
		if n.Data != "meta" || !strings.EqualFold(a["http-equiv"], "refresh") {
			return nil
		}
		if len(out) == 32 {
			return al.Reject(al.Limit)
		}
		raw, has := a["content"]
		if !has {
			return al.Reject(al.Invalid)
		}
		if len(raw) > 2176 {
			return al.Reject(al.Limit)
		}
		delay, tail, hasTarget := strings.Cut(raw, ";")
		nsec, e := savedMetadataInt(strings.Trim(delay, " \t"))
		if e != nil {
			return e
		}
		var href any
		if hasTarget {
			k, v, ok := strings.Cut(strings.Trim(tail, " \t"), "=")
			if !ok || !strings.EqualFold(k, "url") {
				return al.Reject(al.Invalid)
			}
			s, e := savedMetadataTarget(v)
			if e != nil {
				return e
			}
			if strings.ContainsAny(s, "\"'") {
				return al.Reject(al.Invalid)
			}
			href = s
		}
		out = append(out, al.Inputs{"delay_seconds": nsec, "authored_target": href})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func decodeSavedHSTS(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v := in["values"].([]any)
	if len(v) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	s, ok := v[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	age := int64(0)
	for part := range strings.SplitSeq(s, ";") {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, value, eq := strings.Cut(strings.Trim(part, " \t"), "=")
		key = strings.ToLower(key)
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		switch key {
		case "max-age":
			if !eq {
				return nil, al.Reject(al.Invalid)
			}
			n, e := savedMetadataInt(value)
			if e != nil {
				return nil, e
			}
			age = n
		case "includesubdomains", "preload":
			if eq {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if !seen["max-age"] {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"max_age_seconds": age, "include_subdomains": seen["includesubdomains"], "preload_token": seen["preload"]}, nil
}
func joinSavedSiblingLeaves(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	k, e := xmlQueryName(in["key"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	v, e := xmlQueryName(in["value"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	if k == v {
		return nil, al.Reject(al.Invalid)
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	seen := map[string]bool{}
	bytes := 0
	var visit func(*xn) error
	visit = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == p {
			var key, value *xn
			for _, c := range n.kids {
				switch c.name {
				case k:
					if key != nil {
						return al.Reject(al.Conflict)
					}
					key = c
				case v:
					if value != nil {
						return al.Reject(al.Conflict)
					}
					value = c
				}
			}
			if key == nil || key.text.Len() == 0 || len(key.kids) != 0 || value == nil || len(value.kids) != 0 {
				return al.Reject(al.Invalid)
			}
			id, data := key.text.String(), value.text.String()
			if seen[id] {
				return al.Reject(al.Conflict)
			}
			seen[id] = true
			bytes += len(id) + len(data)
			if len(out) == 256 || len(id) > 512 || len(data) > 8192 || bytes > 65536 {
				return al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"key": id, "text": data})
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
func auditSavedRequiredResponseHeaders(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	h, e := projectSavedResponseHeaders(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "status_selector": in["status_selector"]})
	if e != nil {
		return nil, e
	}
	names := in["observed_names"].([]any)
	if len(names) > 256 {
		return nil, al.Reject(al.Limit)
	}
	observed := map[string]bool{}
	for _, v := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || s == "" || len(s) > 128 || scanCacheToken(s, 0) != len(s) {
			return nil, al.Reject(al.Invalid)
		}
		observed[strings.ToLower(s)] = true
	}
	required, present, optional, unlisted := int64(0), int64(0), int64(0), int64(0)
	declared := map[string]bool{}
	for _, raw := range h.([]any) {
		x := raw.(al.Inputs)
		name := x["name"].(string)
		declared[name] = true
		if x["required"] == true {
			required++
			if observed[name] {
				present++
			}
		} else if observed[name] {
			optional++
		}
	}
	for k := range observed {
		if !declared[k] {
			unlisted++
		}
	}
	return al.Inputs{"required": required, "required_present": present, "required_missing": required - present, "optional_present": optional, "unlisted_names": unlisted, "all_required_present": required == present}, nil
}
