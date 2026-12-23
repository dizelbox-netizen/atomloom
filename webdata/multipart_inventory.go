package webdata

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const formBodyCap = 256 << 10
const formPartCap = 64

func registerSavedMultipart(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "http.inventory_saved_form_parts", Version: "1.0.0",
		Inputs: al.Ports{"content_type_values": al.Array, "body_base64": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: inventorySavedMultipart})
}

func formPartMeta(ctx context.Context, header []byte) (string, string, error) {
	invalid := al.Reject(al.Invalid)
	var disposition string
	seenType := false
	for line := range strings.SplitSeq(string(header), "\r\n") {
		at := strings.IndexByte(line, ':')
		if at <= 0 {
			return "", "", invalid
		}
		for i := 0; i < at; i++ {
			if !linkHeaderTchar(line[i]) {
				return "", "", invalid
			}
		}
		key, val := strings.ToLower(line[:at]), line[at+1:]
		for i := range len(val) {
			if b := val[i]; b != '\t' && (b < ' ' || b > '~') {
				return "", "", invalid
			}
		}
		switch key {
		case "content-disposition":
			if disposition != "" || strings.TrimSpace(val) == "" {
				return "", "", invalid
			}
			disposition = val
		case "content-type":
			if seenType {
				return "", "", invalid
			}
			seenType = true
			v, e := decodeSavedContentType(ctx, []any{val})
			if e != nil {
				return "", "", e
			}
			if strings.HasPrefix(v.(al.Inputs)["media_type"].(string), "multipart/") {
				return "", "", invalid
			}
		default:
			return "", "", invalid
		}
	}
	p := linkHeaderCursor{text: disposition}
	p.ows()
	if strings.ToLower(p.token()) != "form-data" {
		return "", "", invalid
	}
	var name string
	hasName, hasFile := false, false
	for p.ows(); p.off < len(p.text); p.ows() {
		if !p.take(';') {
			return "", "", invalid
		}
		p.ows()
		key := strings.ToLower(p.token())
		p.ows()
		if !p.take('=') {
			return "", "", invalid
		}
		p.ows()
		quoted := p.off < len(p.text) && p.text[p.off] == '"'
		val, e := dispositionPlain(&p)
		if e != nil || !quoted && val == "" {
			return "", "", invalid
		}
		switch key {
		case "name":
			if hasName || val == "" || strings.ContainsRune(val, '\t') {
				return "", "", invalid
			}
			if len(val) > 255 {
				return "", "", al.Reject(al.Limit)
			}
			hasName, name = true, val
		case "filename":
			if hasFile {
				return "", "", invalid
			}
			hasFile = true
		default:
			return "", "", invalid
		}
	}
	if !hasName {
		return "", "", invalid
	}
	if hasFile {
		return name, "file", nil
	}
	return name, "field", nil
}

func inventorySavedMultipart(ctx context.Context, in al.Inputs) (any, error) {
	invalid := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	fields, ok := in["content_type_values"].([]any)
	encoded, bok := in["body_base64"].(string)
	if len(in) != 2 || !ok || !bok {
		return nil, invalid
	}
	typ, e := decodeSavedContentType(ctx, fields)
	if e != nil {
		return nil, e
	}
	meta := typ.(al.Inputs)
	params := meta["parameters"].(al.Inputs)
	boundary, b := params["boundary"].(string)
	if meta["media_type"] != "multipart/form-data" || len(params) != 1 || !b || len(boundary) < 1 || len(boundary) > 70 {
		return nil, invalid
	}
	for i := range len(boundary) {
		c := boundary[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.ContainsRune("'()+_,-./:=?", rune(c))) {
			return nil, invalid
		}
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(formBodyCap) {
		return nil, al.Reject(al.Limit)
	}
	if strings.ContainsAny(encoded, "\r\n") {
		return nil, invalid
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
		return nil, invalid
	}
	if len(raw) > formBodyCap {
		return nil, al.Reject(al.Limit)
	}
	marker := []byte("--" + boundary)
	mid := []byte("\r\n--" + boundary)
	raw, ok = bytes.CutPrefix(raw, marker)
	if !ok {
		return nil, invalid
	}
	rows := make([]any, 0)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bytes.Equal(raw, []byte("--\r\n")) {
			return rows, nil
		}
		raw, ok = bytes.CutPrefix(raw, []byte("\r\n"))
		if !ok {
			return nil, invalid
		}
		if len(rows) == formPartCap {
			return nil, al.Reject(al.Limit)
		}
		cut := bytes.Index(raw[:min(len(raw), 4096+4)], []byte("\r\n\r\n"))
		if cut < 0 {
			if len(raw) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			return nil, invalid
		}
		name, kind, e := formPartMeta(ctx, raw[:cut])
		if e != nil {
			return nil, e
		}
		payload := raw[cut+4:]
		start := 0
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			off := bytes.Index(payload[start:], mid)
			if off < 0 {
				return nil, invalid
			}
			off += start
			tail := payload[off+len(mid):]
			if bytes.HasPrefix(tail, []byte("\r\n")) || bytes.HasPrefix(tail, []byte("--\r\n")) {
				rows = append(rows, al.Inputs{"name": name, "kind": kind, "body_bytes": int64(off)})
				raw = tail
				break
			}
			start = off + len(mid)
		}
	}
}
