package webdata

import (
	"context"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	savedDispositionMaxBytes = 2048
	savedDispositionNameMax  = 255
)

func registerSavedContentDisposition(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.decode_content_disposition", Version: "1.0.0",
			Inputs: al.Ports{"values": al.Array}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return decodeSavedContentDisposition(in["values"].([]any))
		},
	})
}

func dispositionInvalid() error { return al.Reject(al.Invalid) }

func decodeSavedContentDisposition(values []any) (any, error) {
	if len(values) != 1 {
		return nil, dispositionInvalid()
	}
	text, ok := values[0].(string)
	if !ok {
		return nil, dispositionInvalid()
	}
	if len(text) > savedDispositionMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b != '\t' && (b < ' ' || b > '~') {
			return nil, dispositionInvalid()
		}
	}
	p := linkHeaderCursor{text: text}
	p.ows()
	kind := strings.ToLower(p.token())
	if kind != "attachment" && kind != "inline" {
		return nil, dispositionInvalid()
	}
	var plain, extended string
	seenPlain, seenExtended := false, false
	for p.ows(); p.off < len(text); p.ows() {
		if !p.take(';') {
			return nil, dispositionInvalid()
		}
		p.ows()
		key := strings.ToLower(p.token())
		p.ows()
		if !p.take('=') {
			return nil, dispositionInvalid()
		}
		p.ows()
		switch key {
		case "filename":
			if seenPlain {
				return nil, dispositionInvalid()
			}
			seenPlain = true
			var err error
			plain, err = dispositionPlain(&p)
			if err != nil {
				return nil, err
			}
			if err := checkDispositionName(plain); err != nil {
				return nil, err
			}
		case "filename*":
			if seenExtended {
				return nil, dispositionInvalid()
			}
			seenExtended = true
			var err error
			extended, err = dispositionExtended(p.token())
			if err != nil {
				return nil, err
			}
			if err := checkDispositionName(extended); err != nil {
				return nil, err
			}
		default:
			return nil, dispositionInvalid()
		}
	}
	out := al.Inputs{"disposition": kind, "filename": nil, "filename_source": nil}
	if seenExtended {
		out["filename"], out["filename_source"] = extended, "filename*"
	} else if seenPlain {
		out["filename"], out["filename_source"] = plain, "filename"
	}
	return out, nil
}

func dispositionPlain(p *linkHeaderCursor) (string, error) {
	if !p.take('"') {
		return p.token(), nil
	}
	var out strings.Builder
	for p.off < len(p.text) {
		if p.take('"') {
			return out.String(), nil
		}
		if p.take('\\') && (p.off == len(p.text) || (p.text[p.off] != '"' && p.text[p.off] != '\\')) {
			return "", dispositionInvalid()
		}
		out.WriteByte(p.text[p.off])
		p.off++
	}
	return "", dispositionInvalid()
}

func dispositionExtended(raw string) (string, error) {
	const prefix = "UTF-8''"
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", dispositionInvalid()
	}
	raw = raw[len(prefix):]
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b == '%' {
			if i+2 >= len(raw) {
				return "", dispositionInvalid()
			}
			i += 2 // PathUnescape verifies the exact hex digits.
		} else if !linkHeaderTchar(b) || b == 0x27 || b == '*' {
			return "", dispositionInvalid()
		}
	}
	text, err := url.PathUnescape(raw) // '+' is literal, never query-space.
	if err != nil || !utf8.ValidString(text) {
		return "", dispositionInvalid()
	}
	return text, nil
}

func checkDispositionName(name string) error {
	if len(name) > savedDispositionNameMax {
		return al.Reject(al.Limit)
	}
	if name == "" || name == "." || name == ".." || strings.TrimSpace(name) != name ||
		strings.ContainsAny(name, "/\\:") || strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	}) >= 0 {
		return dispositionInvalid()
	}
	return nil
}
