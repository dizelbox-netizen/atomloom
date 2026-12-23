package webdata

import (
	"context"
	"reflect"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerLocalWebComposition(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.prepare_local_request_record", al.Ports{"text": al.String, "method": al.String, "template": al.String, "path_values": al.Object, "query_values": al.Object}, al.Object, prepareLocalRequestRecord},
		{"openapi.bind_saved_json_request_body", al.Ports{"text": al.String, "method": al.String, "path": al.String, "body": al.String}, al.Object, bindLocalJSONBody},
		{"html.project_svg_viewbox_records", al.Ports{"html": al.String}, al.Records, projectLocalSVGViewboxes},
		{"html.project_media_track_records", al.Ports{"html": al.String}, al.Records, projectLocalMediaTracks},
		{"xml.project_repeated_child_values", al.Ports{"text": al.String, "parent": al.Object, "child": al.Object}, al.Records, projectLocalRepeatedLeaves},
		{"http.project_saved_robots_directives", al.Ports{"values": al.Array}, al.Object, projectLocalRobotsDirectives},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func prepareLocalRequestRecord(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["path_values"].(al.Inputs)
	if len(values) > 32 {
		return nil, al.Reject(al.Limit)
	}
	encoded := al.Inputs{}
	for k, v := range values {
		switch x := v.(type) {
		case string:
			encoded[k] = x
		case bool:
			encoded[k] = strconv.FormatBool(x)
		case int64:
			encoded[k] = strconv.FormatInt(x, 10)
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	path, e := bindLocalPathSegments(ctx, al.Inputs{"template": in["template"], "parameters": encoded})
	if e != nil {
		return nil, e
	}
	recovered, e := bindSavedScalarPath(ctx, al.Inputs{"text": in["text"], "method": in["method"], "template": in["template"], "saved_path": path})
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(values, recovered) {
		return nil, al.Reject(al.Invalid)
	}
	q, e := prepareSavedScalarQuery(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["template"], "values": in["query_values"]})
	if e != nil {
		return nil, e
	}
	target := path.(string)
	if s := q.(string); s != "" {
		target += "?" + s
	}
	if len(target) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"method": in["method"], "target": target}, nil
}

func bindLocalJSONBody(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	source := in["body"].(string)
	if len(source) > 128<<10 {
		return nil, al.Reject(al.Limit)
	}
	rule, e := compileLocalOpenAPIBody(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "body": "request"})
	if e != nil {
		return nil, e
	}
	v, e := al.Decode([]byte(source))
	if e != nil {
		return nil, e
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	schema := rule.(al.Inputs)
	fields := schema["fields"].(al.Inputs)
	if len(obj) > len(fields) {
		return nil, al.Reject(al.Invalid)
	}
	for _, raw := range schema["required"].([]any) {
		if _, ok := obj[raw.(string)]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	for k, x := range obj {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := fields[k].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if string(al.KindOf(x)) != r["type"] {
			return nil, al.Reject(al.Invalid)
		}
		if s, ok := x.(string); ok && strings.ContainsRune(s, '\uFFFD') {
			return nil, al.Reject(al.Invalid)
		}
	}
	return obj, nil
}

func projectLocalSVGViewboxes(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if n.Type != html.ElementNode {
			return true, nil
		}
		if n.Namespace == "svg" {
			if n.Data != "svg" {
				return true, nil
			}
			a := selectAttrs(n)
			v, exists := a["viewBox"]
			if !exists {
				return true, nil
			}
			if len(v) > 128 || len(out) == 128 {
				return false, al.Reject(al.Limit)
			}
			parts := strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) })
			if len(parts) != 4 {
				return false, al.Reject(al.Invalid)
			}
			values := [4]int64{}
			for i, s := range parts {
				a, e := strconv.ParseInt(s, 10, 64)
				if e != nil || strconv.FormatInt(a, 10) != s {
					return false, al.Reject(al.Invalid)
				}
				values[i] = a
			}
			if values[2] <= 0 || values[3] <= 0 {
				return false, al.Reject(al.Invalid)
			}
			label, exists := a["aria-label"]
			var authored any
			if exists {
				if len(label) > 512 {
					return false, al.Reject(al.Limit)
				}
				authored = label
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "x": values[0], "y": values[1], "width": values[2], "height": values[3], "authored_label": authored})
			return true, nil
		}
		return !htmlDocSkip(n), nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectLocalMediaTracks(ctx context.Context, in al.Inputs) (any, error) {
	doc, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	media := int64(0)
	total := 0
	e = htmlDocVisit(doc, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "video") && !htmlDocIs(n, "audio") {
			return true, nil
		}
		media++
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !htmlDocIs(c, "track") {
				continue
			}
			a := selectAttrs(c)
			src := strings.Trim(a["src"], " \t\r\n\f")
			if src == "" || strings.ContainsAny(src, "\x00\r\n\uFFFD") {
				return false, al.Reject(al.Invalid)
			}
			if len(src) > 2048 || len(out) == 256 {
				return false, al.Reject(al.Limit)
			}
			total += len(src)
			var kind, language, label any
			for _, key := range []string{"kind", "srclang", "label"} {
				if s, ok := a[key]; ok {
					if len(s) > 1024 {
						return false, al.Reject(al.Limit)
					}
					total += len(s)
					switch key {
					case "kind":
						switch s {
						case "subtitles", "captions", "descriptions", "chapters", "metadata":
							kind = s
						default:
							return false, al.Reject(al.Invalid)
						}
					case "srclang":
						language = s
					case "label":
						label = s
					}
				}
			}
			if total > 65536 {
				return false, al.Reject(al.Limit)
			}
			_, def := a["default"]
			out = append(out, al.Inputs{"media_ordinal": media, "media_tag": n.Data, "src": src, "kind": kind, "language": language, "label": label, "default_attribute": def})
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func projectLocalRepeatedLeaves(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parent, e := xmlQueryName(in["parent"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	child, e := xmlQueryName(in["child"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	root, e := parseBoundedXMLProfileContext(ctx, in["text"].(string), true, false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	bytes, total := 0, 0
	var visit func(*xn) error
	visit = func(n *xn) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if n.name == parent {
			if len(out) == 256 {
				return al.Reject(al.Limit)
			}
			hits := []any{}
			for _, c := range n.kids {
				if c.name != child {
					continue
				}
				if len(c.kids) > 0 {
					return al.Reject(al.Invalid)
				}
				if len(hits) == 128 || total == 512 || c.text.Len() > 8192 || c.text.Len() > 65536-bytes {
					return al.Reject(al.Limit)
				}
				total++
				bytes += c.text.Len()
				hits = append(hits, c.text.String())
			}
			out = append(out, al.Inputs{"parent_ordinal": int64(len(out) + 1), "values": hits})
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
func projectLocalRobotsDirectives(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	values := in["values"].([]any)
	if len(values) > 16 {
		return nil, al.Reject(al.Limit)
	}
	known := []string{"noindex", "nofollow", "noarchive", "nosnippet", "noimageindex", "notranslate"}
	active := map[string]bool{}
	bytes, count := 0, 0
	for _, raw := range values {
		s, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 4096-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += len(s)
		for token := range strings.SplitSeq(s, ",") {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			count++
			if count > 64 {
				return nil, al.Reject(al.Limit)
			}
			k := strings.ToLower(strings.Trim(token, " \t"))
			switch k {
			case "none":
				active["noindex"] = true
				active["nofollow"] = true
			case "all": // No negative directive; does not override another declaration.
			default:
				if k != "noindex" && k != "nofollow" && k != "noarchive" && k != "nosnippet" && k != "noimageindex" && k != "notranslate" {
					return nil, al.Reject(al.Invalid)
				}
				active[k] = true
			}
		}
	}
	out := al.Inputs{}
	for _, k := range known {
		out[k] = active[k]
	}
	return out, nil
}
