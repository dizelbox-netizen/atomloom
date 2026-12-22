package std

import (
	"io"
	"mime"
	"mime/multipart"
	"regexp"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mailMultipartMaxParts = 32
	mailMultipartMaxBody  = 256 << 10
)

var mailMultipartType = regexp.MustCompile(`(?i)^multipart/mixed[ \t]*;[ \t]*boundary[ \t]*=[ \t]*(?:"([a-z0-9_.=-]{1,70})"|([a-z0-9_.-]{1,70}))$`)
var mailMultipartLeaf = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$%&'+.^_\x60|~-]*/[a-z0-9][a-z0-9!#$%&'+.^_\x60|~-]*$`)

func registerMailMultipartInventory(r *al.Registry) error {
	return add(r, "mail.multipart_inventory", al.Ports{"message": al.String}, al.Records, mailMultipartInventory)
}

func mailMultipartHeader(text string, leaf bool) (map[string][]string, int, error) {
	wanted := map[string]bool{"content-type": true, "content-transfer-encoding": true, "content-encoding": true, "mime-version": true, "content-disposition": true}
	h, at, err := mailHeaderReadBodyOffset(text, wanted)
	if err != nil {
		return nil, 0, err
	}
	for name := range wanted {
		if len(h[name]) > 1 {
			return nil, 0, al.Reject(al.Conflict)
		}
	}
	if len(h["content-type"]) != 1 || len(h["content-encoding"]) != 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	if version := h["mime-version"]; len(version) > 0 && version[0] != "1.0" {
		return nil, 0, al.Reject(al.Invalid)
	}
	if cte := h["content-transfer-encoding"]; len(cte) > 0 {
		switch strings.ToLower(cte[0]) {
		case "7bit", "8bit":
		case "binary", "base64", "quoted-printable":
			if !leaf {
				return nil, 0, al.Reject(al.Invalid)
			}
		default:
			return nil, 0, al.Reject(al.Invalid)
		}
	}
	if !leaf && len(h["content-disposition"]) != 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	return h, at, nil
}

func mailMultipartLeafMeta(h map[string][]string) (al.Inputs, error) {
	typ, _, err := mime.ParseMediaType(h["content-type"][0])
	if err != nil || len(typ) > 127 || !mailMultipartLeaf.MatchString(typ) ||
		strings.HasPrefix(typ, "multipart/") || strings.HasPrefix(typ, "message/") {
		return nil, al.Reject(al.Invalid)
	}
	var disp any
	if v := h["content-disposition"]; len(v) > 0 {
		name, _, err := mime.ParseMediaType(v[0])
		if err != nil || (name != "inline" && name != "attachment") {
			return nil, al.Reject(al.Invalid)
		}
		disp = name
	}
	return al.Inputs{"media_type": typ, "disposition": disp}, nil
}

func mailMultipartEOL(text string, offset int) string {
	if offset >= 2 && text[offset-2:offset] == "\r\n" {
		return "\r\n"
	}
	return "\n"
}

// mailMultipartFrame recognizes only exact consecutive boundary lines; no
// malformed lookalike, preamble, epilogue, padding or style switch is allowed.
func mailMultipartFrame(text, prefix, eol string) (int, string, bool, error) {
	for at := 0; at < len(text); {
		n := strings.IndexByte(text[at:], '\n')
		if strings.HasPrefix(text[at:], prefix) {
			if n < 0 || mailMultipartEOL(text, at+n+1) != eol {
				return 0, "", false, al.Reject(al.Invalid)
			}
			switch text[at : at+n+1] {
			case prefix + eol, prefix + "--" + eol:
				end := at
				if at > 0 {
					if !strings.HasSuffix(text[:at], eol) {
						return 0, "", false, al.Reject(al.Invalid)
					}
					end -= len(eol)
				}
				rest := text[at+n+1:]
				close := text[at:at+n+1] == prefix+"--"+eol
				if close && rest != "" {
					return 0, "", false, al.Reject(al.Invalid)
				}
				return end, rest, close, nil
			default:
				return 0, "", false, al.Reject(al.Invalid)
			}
		}
		if n < 0 {
			break
		}
		at += n + 1
	}
	return 0, "", false, al.Reject(al.Invalid)
}

func mailMultipartInventory(in al.Inputs) (any, error) {
	text := in["message"].(string)
	if len(text) > mailHeaderMaxMessage {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, al.Reject(al.Invalid)
	}
	h, at, err := mailMultipartHeader(text, false)
	if err != nil {
		return nil, err
	}
	typ := mailMultipartType.FindStringSubmatch(h["content-type"][0])
	if typ == nil {
		return nil, al.Reject(al.Invalid)
	}
	boundary := typ[1] + typ[2]
	eol := mailMultipartEOL(text, at)
	prefix := "--" + boundary
	body := text[at:]
	if !strings.HasPrefix(body, prefix+eol) {
		return nil, al.Reject(al.Invalid)
	}
	rest := body[len(prefix+eol):]
	rows := []any{}
	for {
		if len(rows) >= mailMultipartMaxParts {
			return nil, al.Reject(al.Limit)
		}
		part, offset, err := mailMultipartHeader(rest, true)
		if err != nil {
			return nil, err
		}
		if mailMultipartEOL(rest, offset) != eol {
			return nil, al.Reject(al.Invalid)
		}
		meta, err := mailMultipartLeafMeta(part)
		if err != nil {
			return nil, err
		}
		n, next, done, err := mailMultipartFrame(rest[offset:], prefix, eol)
		if err != nil {
			return nil, err
		}
		if n > mailMultipartMaxBody {
			return nil, al.Reject(al.Limit)
		}
		meta["raw_body_bytes"] = int64(n)
		rows = append(rows, meta)
		if done {
			break
		}
		rest = next
	}
	// Verify the profile's structural counts against Go's raw multipart
	// implementation. NextPart is deliberately avoided: it can decode
	// quoted-printable transparently. Nothing is stored or returned as data.
	rr := multipart.NewReader(strings.NewReader(body), boundary)
	for _, item := range rows {
		p, err := rr.NextRawPart()
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		n, err := io.Copy(io.Discard, io.LimitReader(p, mailMultipartMaxBody+1))
		if err != nil || n != item.(al.Inputs)["raw_body_bytes"].(int64) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if _, err := rr.NextRawPart(); err != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}
