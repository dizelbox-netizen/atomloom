package webdata

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebVariants(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_figure_records", al.Ports{"html": al.String}, al.Records, projectSavedFigures},
		{"html.extract_marked_code_blocks", al.Ports{"html": al.String, "class": al.String}, al.Records, extractSavedCodeBlocks},
		{"xml.project_qualified_attribute_tokens", al.Ports{"text": al.String, "element": al.Object, "attribute": al.Object}, al.Records, projectSavedXMLAttrTokens},
		{"http.choose_saved_representation_variant", al.Ports{"accept": al.Array, "accept_encoding": al.Array, "variants": al.Records}, al.Object, chooseSavedVariant},
		{"http.decode_cors_metadata_shape", al.Ports{"allow_origin": al.Array, "allow_credentials": al.Array}, al.Object, decodeSavedCORSShape},
		{"openapi.project_declared_form_fields", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Records, projectSavedFormFields},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func projectSavedFigures(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "figure") {
			return true, nil
		}
		if len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		var caption, src, alt any
		hasCaption, hasImage := false, false
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			switch {
			case htmlDocIs(x, "figcaption"):
				if hasCaption {
					return false, al.Reject(al.Conflict)
				}
				hasCaption = true
				t, e := htmlDocText(x)
				if e != nil {
					return false, e
				}
				caption = t
				bytes += len(t)
			case htmlDocIs(x, "img"):
				if hasImage {
					return false, al.Reject(al.Conflict)
				}
				hasImage = true
				attributes := selectAttrs(x)
				for _, k := range []string{"src", "alt"} {
					if v, ok := attributes[k]; ok {
						if len(v) > 4096 {
							return false, al.Reject(al.Limit)
						}
						if strings.ContainsAny(v, "\x00\uFFFD") {
							return false, al.Reject(al.Invalid)
						}
						bytes += len(v)
						if k == "src" {
							src = v
						} else {
							alt = v
						}
					}
				}
			}
		}
		if bytes > 128<<10 {
			return false, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"caption": caption, "has_direct_image": hasImage, "src": src, "alt": alt})
		// Nested figures are intentionally separate observations.
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func extractSavedCodeBlocks(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	marker := in["class"].(string)
	if marker == "" || len(marker) > 64 || !utf8.ValidString(marker) || strings.ContainsAny(marker, " \t\n\r\f\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	bytes := 0
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "code") || n.Parent == nil || !htmlDocIs(n.Parent, "pre") {
			return true, nil
		}
		exists := false
		for _, t := range strings.FieldsFunc(htmlDocAttr(n, "class"), func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }) {
			if t == marker {
				exists = true
				break
			}
		}
		if !exists {
			return false, nil
		}
		if len(out) == 64 {
			return false, al.Reject(al.Limit)
		}
		var text strings.Builder
		if e := htmlDocVisit(n, func(x *html.Node) (bool, error) {
			if ctx.Err() != nil {
				return false, al.Reject(al.Canceled)
			}
			if htmlDocSkip(x) {
				return false, nil
			}
			if x.Type == html.TextNode {
				if len(x.Data) > 8192-text.Len() || len(x.Data) > 65536-bytes {
					return false, al.Reject(al.Limit)
				}
				text.WriteString(x.Data)
				bytes += len(x.Data)
			}
			return true, nil
		}); e != nil {
			return false, e
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "text": text.String()})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func projectSavedXMLAttrTokens(ctx context.Context, in al.Inputs) (any, error) {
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
	n, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes := 0
	var visit func(*xn) error
	visit = func(node *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if node.name == elem {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			present := false
			outTokens := []any{}
			for _, a := range node.a {
				if a.Name != attr {
					continue
				}
				present = true
				for _, s := range strings.FieldsFunc(a.Value, func(r rune) bool { return strings.ContainsRune(" \t\r\n", r) }) {
					if len(s) > 256 || len(outTokens) == 64 || len(s) > 65536-bytes {
						return al.Reject(al.Limit)
					}
					bytes += len(s)
					outTokens = append(outTokens, s)
				}
				break
			}
			out = append(out, al.Inputs{"occurrence": int64(len(out) + 1), "present": present, "tokens": outTokens})
		}
		for _, c := range node.kids {
			if e := visit(c); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(n); e != nil {
		return nil, e
	}
	return out, nil
}

func chooseSavedVariant(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	variants := in["variants"].([]any)
	if len(variants) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(variants) > 16 {
		return nil, al.Reject(al.Limit)
	}
	winner, product, bestMedia, bestCoding := int64(-1), int64(0), int64(0), int64(0)
	seen := map[[2]string]bool{}
	for i, x := range variants {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		media, a := r["media"].(string)
		coding, b := r["coding"].(string)
		if !a || !b {
			return nil, al.Reject(al.Invalid)
		}
		k := [2]string{strings.ToLower(media), strings.ToLower(coding)}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		m, e := chooseSavedMediaOffer(ctx, al.Inputs{"values": in["accept"], "offers": []any{media}})
		if e != nil {
			return nil, e
		}
		c, e := chooseLocalCoding(ctx, al.Inputs{"values": in["accept_encoding"], "offers": []any{coding}})
		if e != nil {
			return nil, e
		}
		mr, cr := m.(al.Inputs), c.(al.Inputs)
		if mr["selected"] != true || cr["selected"] != true {
			continue
		}
		mq, cq := mr["quality_milli"].(int64), cr["quality_milli"].(int64)
		// Both component scores are bounded to 1000.
		p := mq * cq
		if p > product {
			winner, product, bestMedia, bestCoding = int64(i), p, mq, cq
		}
	}
	if winner < 0 {
		return al.Inputs{"selected": false, "variant_index": nil, "media_quality_milli": nil, "coding_quality_milli": nil}, nil
	}
	return al.Inputs{"selected": true, "variant_index": winner, "media_quality_milli": bestMedia, "coding_quality_milli": bestCoding}, nil
}

func decodeSavedCORSShape(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	origin, credentials := in["allow_origin"].([]any), in["allow_credentials"].([]any)
	if len(origin) > 1 || len(credentials) > 1 {
		return nil, al.Reject(al.Invalid)
	}
	kind := "absent"
	if len(origin) == 1 {
		v, ok := origin[0].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(v) > 512 {
			return nil, al.Reject(al.Limit)
		}
		s := strings.Trim(v, " \t")
		switch s {
		case "*":
			kind = "wildcard"
		case "null":
			kind = "null"
		default:
			for i := 0; i < len(s); i++ {
				if s[i] < '!' || s[i] > '~' {
					return nil, al.Reject(al.Invalid)
				}
			}
			u, e := url.Parse(s)
			if e != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(s, "#\\") || strings.HasSuffix(u.Host, ":") {
				return nil, al.Reject(al.Invalid)
			}
			if p := u.Port(); p != "" {
				n := 0
				for i := 0; i < len(p); i++ {
					if p[i] < '0' || p[i] > '9' || n > 65535 {
						return nil, al.Reject(al.Invalid)
					}
					n = n*10 + int(p[i]-'0')
				}
				if n < 1 || n > 65535 {
					return nil, al.Reject(al.Invalid)
				}
			}
			kind = "origin"
		}
	}
	declared := false
	if len(credentials) == 1 {
		v, ok := credentials[0].(string)
		if !ok || len(v) > 64 || strings.Trim(v, " \t") != "true" {
			return nil, al.Reject(al.Invalid)
		}
		declared = true
	}
	return al.Inputs{"origin_kind": kind, "credentials_declared": declared, "wildcard_with_credentials": kind == "wildcard" && declared}, nil
}

func projectSavedFormFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, e := openAPIDeclaredSelect(in); e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	op := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	body, ok := op["requestBody"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if _, ref := body["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	content, ok := body["content"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	entry, ok := content["application/x-www-form-urlencoded"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if _, enc := entry["encoding"]; enc {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := entry["schema"].(al.Inputs)
	if !ok || raw["type"] != "object" || raw["additionalProperties"] != false {
		return nil, al.Reject(al.Invalid)
	}
	for k := range raw {
		if k != "type" && k != "additionalProperties" && k != "properties" && k != "required" {
			return nil, al.Reject(al.Invalid)
		}
	}
	fields, ok := raw["properties"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(fields) > 64 {
		return nil, al.Reject(al.Limit)
	}
	required := map[string]bool{}
	if v, has := raw["required"]; has {
		list, ok := v.([]any)
		if !ok || len(list) > len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		for _, x := range list {
			k, ok := x.(string)
			if !ok || required[k] || fields[k] == nil {
				return nil, al.Reject(al.Invalid)
			}
			required[k] = true
		}
	}
	names := []string{}
	for k := range fields {
		names = append(names, k)
	}
	slices.Sort(names)
	out := []any{}
	for _, k := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if k == "" || len(k) > 64 || scanCacheToken(k, 0) != len(k) {
			return nil, al.Reject(al.Invalid)
		}
		r, ok := fields[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		typ, ok := r["type"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if typ == "integer" {
			if len(r) != 2 || r["format"] != "int64" {
				return nil, al.Reject(al.Invalid)
			}
			typ = "int64"
		} else if len(r) != 1 || (typ != "string" && typ != "boolean") {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"name": k, "kind": typ, "required": required[k]})
	}
	return out, nil
}
