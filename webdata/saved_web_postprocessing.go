package webdata

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedWebPostprocessing(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"html.project_jsonld_named_properties", al.Ports{"html": al.String, "type": al.String, "fields": al.Array}, al.Records, projectSavedJSONLDProperties},
		{"html.project_authored_download_links", al.Ports{"html": al.String}, al.Records, projectSavedDownloadLinks},
		{"http.compare_saved_media_parameters", al.Ports{"before": al.Array, "after": al.Array}, al.Object, compareSavedMediaParams},
		{"http.audit_saved_method_status_body", al.Ports{"method": al.String, "status": al.Int, "body_bytes": al.Int}, al.Object, auditSavedGenericBody},
		{"openapi.project_declared_operation_links", al.Ports{"text": al.String, "method": al.String, "path": al.String, "status_selector": al.String}, al.Records, projectSavedOperationLinks},
		{"feed.normalize_enclosure_declarations", al.Ports{"rows": al.Records}, al.Records, normalizeSavedEnclosureRecords},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func projectSavedJSONLDProperties(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	typ := in["type"].(string)
	if typ == "" || len(typ) > 128 || !utf8.ValidString(typ) || strings.ContainsAny(typ, "\x00\uFFFD") {
		return nil, al.Reject(al.Invalid)
	}
	fields := in["fields"].([]any)
	if len(fields) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(fields) > 32 {
		return nil, al.Reject(al.Limit)
	}
	names := []string{}
	seen := map[string]bool{}
	for _, x := range fields {
		s, ok := x.(string)
		if !ok || s == "" || len(s) > 64 || strings.HasPrefix(s, "@") || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		names = append(names, s)
	}
	raw, e := htmlJSONLDBlocks(doc, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	scanned, bytes := 0, 2
	for _, block := range raw.([]any) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, e := al.Decode([]byte(block.(al.Inputs)["json"].(string)))
		if e != nil {
			return nil, e
		}
		var nodes []any
		switch t := v.(type) {
		case []any:
			nodes = t
		case al.Inputs:
			nodes = []any{t}
			if graph, exists := t["@graph"]; exists {
				g, ok := graph.([]any)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				nodes = append(nodes, g...)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		for _, v := range nodes {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			scanned++
			if scanned > 256 {
				return nil, al.Reject(al.Limit)
			}
			n, ok := v.(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			matches := false
			switch ty := n["@type"].(type) {
			case nil:
			case string:
				matches = ty == typ
			case []any:
				for _, v := range ty {
					t, ok := v.(string)
					if !ok {
						return nil, al.Reject(al.Invalid)
					}
					if t == typ {
						matches = true
					}
				}
			default:
				return nil, al.Reject(al.Invalid)
			}
			if !matches {
				continue
			}
			row := al.Inputs{}
			for _, k := range names {
				x := n[k]
				switch v := x.(type) {
				case nil, bool, int64:
				case string:
					if len(v) > 8192 {
						return nil, al.Reject(al.Limit)
					}
					if strings.ContainsRune(v, '\uFFFD') {
						return nil, al.Reject(al.Invalid)
					}
				default:
					return nil, al.Reject(al.Invalid)
				}
				row[k] = x
			}
			b, e := json.Marshal(row)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			bytes += len(b) + 1
			if bytes > 128<<10 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func projectSavedDownloadLinks(ctx context.Context, in al.Inputs) (any, error) {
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
		if !htmlDocIs(n, "a") {
			return true, nil
		}
		a := selectAttrs(n)
		filename, ok := a["download"]
		if !ok {
			return true, nil
		}
		href, ok := a["href"]
		if !ok || strings.TrimSpace(href) == "" || strings.ContainsAny(href, "\x00\r\n\uFFFD") || strings.ContainsAny(filename, "\x00\r\n\uFFFD") {
			return false, al.Reject(al.Invalid)
		}
		if len(filename) > 512 || len(href) > 2048 || len(out) == 128 {
			return false, al.Reject(al.Limit)
		}
		bytes += len(href) + len(filename)
		if bytes > 65536 {
			return false, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "href": href, "suggested_name": filename})
		return false, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func compareSavedMediaParams(ctx context.Context, in al.Inputs) (any, error) {
	a, e := decodeSavedContentType(ctx, in["before"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := decodeSavedContentType(ctx, in["after"].([]any))
	if e != nil {
		return nil, e
	}
	left, right := a.(al.Inputs), b.(al.Inputs)
	l, r := left["parameters"].(al.Inputs), right["parameters"].(al.Inputs)
	same, changed, removed, added := int64(0), int64(0), int64(0), int64(0)
	for k, v := range l {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := r[k]
		switch {
		case !ok:
			removed++
		case p == v:
			same++
		default:
			changed++
		}
	}
	for k := range r {
		if _, ok := l[k]; !ok {
			added++
		}
	}
	media := left["media_type"] == right["media_type"]
	return al.Inputs{"same_media_type": media, "unchanged_parameters": same, "changed_parameters": changed, "removed_parameters": removed, "added_parameters": added, "same_declaration": media && changed+removed+added == 0}, nil
}

func auditSavedGenericBody(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	method := in["method"].(string)
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT":
	default:
		return nil, al.Reject(al.Invalid)
	}
	status, n := in["status"].(int64), in["body_bytes"].(int64)
	if status < 100 || status > 599 || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	basis := "permitted"
	switch {
	case method == "HEAD":
		basis = "head"
	case status < 200:
		basis = "informational"
	case status == 204 || status == 205 || status == 304:
		basis = "status"
	case method == "CONNECT" && status < 300:
		basis = "tunnel_not_body"
	}
	return al.Inputs{"basis": basis, "body_allowed": basis == "permitted", "consistent": basis == "permitted" || n == 0}, nil
}

func projectSavedOperationLinks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	sel, e := openAPIDeclaredSelect(in)
	if e != nil {
		return nil, e
	}
	if sel == nil {
		return nil, al.Reject(al.Invalid)
	}
	index, e := openAPIDeclaredScan(in["text"].(string))
	if e != nil {
		return nil, e
	}
	ids := map[string]al.Inputs{}
	for _, raw := range index {
		r := raw.(al.Inputs)
		if id, ok := r["operation_id"].(string); ok {
			ids[id] = r
		}
	}
	v, e := al.Decode([]byte(in["text"].(string)))
	if e != nil {
		return nil, e
	}
	op := v.(al.Inputs)["paths"].(al.Inputs)[in["path"].(string)].(al.Inputs)[strings.ToLower(in["method"].(string))].(al.Inputs)
	k := in["status_selector"].(string)
	if k != "default" && (len(k) != 3 || k[0] < '1' || k[0] > '5' || (k[1:] != "XX" && (k[1] < '0' || k[1] > '9' || k[2] < '0' || k[2] > '9'))) {
		return nil, al.Reject(al.Invalid)
	}
	responses, ok := op["responses"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(responses) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if _, exists := responses[k]; !exists {
		return nil, al.Reject(al.Unavailable)
	}
	r, ok := responses[k].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, ref := r["$ref"]; ref {
		return nil, al.Reject(al.Invalid)
	}
	v, exists := r["links"]
	if !exists {
		return []any{}, nil
	}
	links, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(links) > 64 {
		return nil, al.Reject(al.Limit)
	}
	names := []string{}
	for k := range links {
		names = append(names, k)
	}
	slices.Sort(names)
	out := []any{}
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if e := openAPIDeclaredText(name); e != nil {
			return nil, e
		}
		if strings.ContainsRune(name, '\uFFFD') {
			return nil, al.Reject(al.Invalid)
		}
		link, ok := links[name].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		for p := range link {
			if p != "operationId" && p != "description" {
				return nil, al.Reject(al.Invalid)
			}
		}
		id, ok := link["operationId"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		target, ok := ids[id]
		if !ok {
			return nil, al.Reject(al.Unavailable)
		}
		out = append(out, al.Inputs{"name": name, "operation_id": id, "method": target["method"], "path": target["path"]})
	}
	return out, nil
}

func normalizeSavedEnclosureRecords(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	seen := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		key, ok := r["id"].(string)
		if !ok || key == "" || len(key) > 256 || !utf8.ValidString(key) || strings.ContainsAny(key, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		var length, media any
		x, exists := r["length"]
		if !exists {
			return nil, al.Reject(al.Invalid)
		}
		if x != nil {
			s, ok := x.(string)
			if !ok || s == "" || len(s) > 32 {
				return nil, al.Reject(al.Invalid)
			}
			for i := 0; i < len(s); i++ {
				if s[i] < '0' || s[i] > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			n, e := strconv.ParseInt(s, 10, 64)
			if e != nil {
				return nil, al.Reject(al.Limit)
			}
			length = n
		}
		x, exists = r["media"]
		if !exists {
			return nil, al.Reject(al.Invalid)
		}
		if x != nil {
			z, e := decodeSavedContentType(ctx, []any{x})
			if e != nil {
				return nil, e
			}
			media = z.(al.Inputs)["media_type"]
		}
		out = append(out, al.Inputs{"id": key, "declared_bytes": length, "media_type": media})
	}
	return out, nil
}
