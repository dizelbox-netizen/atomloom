package webdata

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

func registerSavedContractComposition(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"openapi.prepare_saved_scalar_query", al.Ports{"text": al.String, "method": al.String, "path": al.String, "values": al.Object}, al.String, prepareSavedScalarQuery},
		{"openapi.audit_declared_request_media", al.Ports{"text": al.String, "method": al.String, "path": al.String, "content_type": al.Array, "body_present": al.Bool}, al.Object, auditSavedRequestMedia},
		{"http.decode_saved_sse_events", al.Ports{"text": al.String}, al.Records, decodeSavedSSE},
		{"http.decode_saved_chunked_body", al.Ports{"wire_base64": al.String}, al.Object, decodeSavedChunkFraming},
		{"http.choose_saved_language_offer", al.Ports{"values": al.Array, "offers": al.Array}, al.Object, chooseSavedLanguage},
		{"html.project_table_header_associations", al.Ports{"html": al.String, "index": al.Int}, al.Records, projectSavedHeaderAssociations},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

func prepareSavedScalarQuery(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v := in["values"].(al.Inputs)
	if len(v) > 64 {
		return nil, al.Reject(al.Limit)
	}
	query := url.Values{}
	rawBytes := 0
	for k, raw := range v {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(k) > 64 || !utf8.ValidString(k) || strings.ContainsAny(k, "\x00\r\n\uFFFD") {
			return nil, al.Reject(al.Invalid)
		}
		var s string
		switch x := raw.(type) {
		case string:
			s = x
		case int64:
			s = strconv.FormatInt(x, 10)
		case bool:
			s = strconv.FormatBool(x)
		default:
			return nil, al.Reject(al.Invalid)
		}
		if !utf8.ValidString(s) {
			return nil, al.Reject(al.Invalid)
		}
		if len(s) > 1024 || len(k)+len(s) > 8192-rawBytes {
			return nil, al.Reject(al.Limit)
		}
		rawBytes += len(k) + len(s)
		query.Set(k, s)
	}
	encoded := query.Encode()
	decoded, e := bindSavedOpenAPIQuery(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"], "query": encoded})
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(decoded, v) {
		return nil, al.Reject(al.Invalid)
	}
	return encoded, nil
}

func auditSavedRequestMedia(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, e := projectDeclaredRequestMedia(ctx, al.Inputs{"text": in["text"], "method": in["method"], "path": in["path"]})
	if e != nil {
		return nil, e
	}
	r := v.(al.Inputs)
	body := in["body_present"].(bool)
	values := in["content_type"].([]any)
	present := len(values) > 0
	var match any
	if present {
		actual, e := decodeSavedContentType(ctx, values)
		if e != nil {
			return nil, e
		}
		mt := actual.(al.Inputs)["media_type"]
		known := false
		for _, x := range r["media_types"].([]any) {
			if x == mt {
				known = true
				break
			}
		}
		match = known
	}
	required := r["required"].(bool)
	declared := r["declared"].(bool)
	consistent := !body && !required || body && declared && match == true
	return al.Inputs{"body_declared": declared, "body_required": required, "body_present": body, "content_type_present": present, "media_type_declared": match, "consistent": consistent}, nil
}

func decodeSavedSSE(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["text"].(string)
	if len(text) > 64<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\uFFFD\ufeff") {
		return nil, al.Reject(al.Invalid)
	}
	out, data := []any{}, []string{}
	var event, id, retry any
	fields, lines := 0, 0
	for text != "" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, rest, ended := strings.Cut(text, "\n")
		text = rest
		if !ended {
			return nil, al.Reject(al.Invalid)
		}
		line = strings.TrimSuffix(line, "\r")
		lines++
		if lines > 2048 || len(line) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		if strings.ContainsRune(line, '\r') {
			return nil, al.Reject(al.Invalid)
		}
		if len(line) == 0 {
			if fields > 0 {
				if len(data) == 0 {
					return nil, al.Reject(al.Invalid)
				}
				if len(out) == 256 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"ordinal": int64(len(out) + 1), "event": event, "id": id, "retry_ms": retry, "data": strings.Join(data, "\n")})
				data = []string{}
				event, id, retry = nil, nil, nil
				fields = 0
			}
			continue
		}
		if line[0] == ':' {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v = strings.TrimPrefix(v, " ")
		fields++
		switch k {
		case "data":
			data = append(data, v)
		case "event":
			if event != nil {
				return nil, al.Reject(al.Conflict)
			}
			event = v
		case "id":
			if id != nil {
				return nil, al.Reject(al.Conflict)
			}
			id = v
		case "retry":
			if retry != nil {
				return nil, al.Reject(al.Conflict)
			}
			if v == "" {
				return nil, al.Reject(al.Invalid)
			}
			for i := 0; i < len(v); i++ {
				if v[i] < '0' || v[i] > '9' {
					return nil, al.Reject(al.Invalid)
				}
			}
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil {
				return nil, al.Reject(al.Limit)
			}
			retry = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if fields != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}

func decodeSavedChunkFraming(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	literal := in["wire_base64"].(string)
	const wireMax = 144 << 10
	const bodyMax = 128 << 10
	if len(literal) > base64.StdEncoding.EncodedLen(wireMax) {
		return nil, al.Reject(al.Limit)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(literal)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != literal {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > wireMax {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
	count := int64(0)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := bytes.Index(raw, []byte("\r\n"))
		if k < 1 || k > 16 {
			return nil, al.Reject(al.Invalid)
		}
		for _, c := range raw[:k] {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return nil, al.Reject(al.Invalid)
			}
		}
		n, e := strconv.ParseUint(string(raw[:k]), 16, 64)
		if e != nil {
			return nil, al.Reject(al.Limit)
		}
		raw = raw[k+2:]
		if n == 0 {
			if !bytes.Equal(raw, []byte("\r\n")) {
				return nil, al.Reject(al.Invalid)
			}
			return al.Inputs{"body_base64": base64.StdEncoding.EncodeToString(out), "body_bytes": int64(len(out)), "chunks": count}, nil
		}
		if count == 256 || n > uint64(bodyMax-len(out)) {
			return nil, al.Reject(al.Limit)
		}
		if n+2 > uint64(len(raw)) || raw[n] != '\r' || raw[n+1] != '\n' {
			return nil, al.Reject(al.Invalid)
		}
		count++
		out = append(out, raw[:n]...)
		raw = raw[n+2:]
	}
}

func chooseSavedLanguage(ctx context.Context, in al.Inputs) (any, error) {
	v, e := decodeSavedLanguageRanges(ctx, al.Inputs{"values": in["values"]})
	if e != nil {
		return nil, e
	}
	ranges := v.([]any)
	offers := in["offers"].([]any)
	if len(offers) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(offers) > 64 {
		return nil, al.Reject(al.Limit)
	}
	best, index, specificity := int64(0), int64(-1), -1
	seen := map[string]bool{}
	for i, raw := range offers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := raw.(string)
		if !ok || s == "*" || strings.ContainsAny(s, ",; \t\r\n") {
			return nil, al.Reject(al.Invalid)
		}
		if _, e := decodeSavedLanguageRanges(ctx, al.Inputs{"values": []any{s}}); e != nil {
			return nil, e
		}
		s = strings.ToLower(s)
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		q, rank := int64(0), -1
		if len(ranges) == 0 {
			q, rank = 1000, 0
		}
		for _, v := range ranges {
			x := v.(al.Inputs)
			r := x["range"].(string)
			n := -1
			if r == "*" {
				n = 0
			} else if s == r || strings.HasPrefix(s, r+"-") {
				n = strings.Count(r, "-") + 1
			}
			if n > rank {
				q, rank = x["quality_milli"].(int64), n
			}
		}
		if q > 0 && (q > best || q == best && rank > specificity) {
			best, index, specificity = q, int64(i), rank
		}
	}
	if index < 0 {
		return al.Inputs{"selected": false, "offer_index": nil, "quality_milli": nil}, nil
	}
	return al.Inputs{"selected": true, "offer_index": index, "quality_milli": best}, nil
}

func projectSavedHeaderAssociations(ctx context.Context, in al.Inputs) (any, error) {
	root, e := boundedCompositionHTML(ctx, in["html"].(string))
	if e != nil {
		return nil, e
	}
	idx := in["index"].(int64)
	if idx < 0 || idx >= 256 {
		return nil, al.Reject(al.Invalid)
	}
	var selected *html.Node
	e = htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if selected != nil || htmlDocSkip(n) {
			return false, nil
		}
		if htmlDocIs(n, "table") {
			if idx == 0 {
				selected = n
			}
			idx--
			return false, nil
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	if selected == nil {
		return nil, al.Reject(al.Unavailable)
	}
	ids := map[string]*html.Node{}
	cells := []*html.Node{}
	e = htmlDocVisit(selected, func(n *html.Node) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		if htmlDocSkip(n) {
			return false, nil
		}
		if htmlDocIs(n, "table") {
			return false, al.Reject(al.Invalid)
		}
		if n.Type == html.ElementNode {
			if id := htmlDocAttr(n, "id"); id != "" {
				if len(id) > 256 {
					return false, al.Reject(al.Limit)
				}
				if ids[id] != nil {
					return false, al.Reject(al.Conflict)
				}
				ids[id] = n
			}
		}
		if htmlDocIs(n, "td") {
			if len(cells) == 256 {
				return false, al.Reject(al.Limit)
			}
			cells = append(cells, n)
		}
		return true, nil
	})
	if e != nil {
		return nil, e
	}
	out := []any{}
	total := 0
	for i, c := range cells {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		attrs := selectAttrs(c)
		raw, present := attrs["headers"]
		names := strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) })
		if len(names) > 32 {
			return nil, al.Reject(al.Limit)
		}
		labels := []any{}
		seen := map[string]bool{}
		for _, name := range names {
			if seen[name] {
				return nil, al.Reject(al.Conflict)
			}
			seen[name] = true
			target := ids[name]
			if target == nil || !htmlDocIs(target, "th") {
				return nil, al.Reject(al.Invalid)
			}
			t, e := htmlDocText(target)
			if e != nil {
				return nil, e
			}
			total += len(t)
			if total > 65536 {
				return nil, al.Reject(al.Limit)
			}
			labels = append(labels, t)
		}
		out = append(out, al.Inputs{"cell_ordinal": int64(i + 1), "headers_attribute": present, "header_labels": labels})
	}
	return out, nil
}
