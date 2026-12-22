package std

import (
	"encoding/base64"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const mailPlainMaxBody = 256 << 10

var mailPlainType = regexp.MustCompile(`(?i)^text/plain[ \t]*;[ \t]*charset[ \t]*=[ \t]*(utf-8|us-ascii|"utf-8"|"us-ascii")$`)

func registerMailPlainBody(r *al.Registry) error {
	return add(r, "mail.decode_plain_text_body", al.Ports{"message": al.String}, al.String, mailDecodePlainBody)
}

func mailDecodePlainBody(in al.Inputs) (any, error) {
	source := in["message"].(string)
	wanted := map[string]bool{"content-type": true, "content-transfer-encoding": true, "content-disposition": true, "content-encoding": true, "mime-version": true}
	header, offset, e := mailHeaderReadBodyOffset(source, wanted)
	if e != nil {
		return nil, e
	}
	for name := range wanted {
		if len(header[name]) > 1 {
			return nil, al.Reject(al.Conflict)
		}
	}
	if len(header["content-type"]) != 1 || len(header["content-encoding"]) != 0 {
		return bad()
	}
	content := mailPlainType.FindStringSubmatch(header["content-type"][0])
	if content == nil {
		return bad()
	}
	if h := header["mime-version"]; len(h) > 0 && h[0] != "1.0" {
		return bad()
	}
	if h := header["content-disposition"]; len(h) > 0 && !strings.EqualFold(h[0], "inline") {
		return bad()
	}
	encoding := "7bit"
	if h := header["content-transfer-encoding"]; len(h) > 0 {
		encoding = strings.ToLower(h[0])
	}
	isASCII := strings.EqualFold(strings.Trim(content[1], "\""), "us-ascii")
	body := source[offset:]
	switch encoding {
	case "7bit":
		isASCII = true
	case "8bit":
	case "base64":
		body, e = mailDecodeLiteralBase64(body)
		if e != nil {
			return nil, e
		}
	default:
		return bad()
	}
	if len(body) > mailPlainMaxBody {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(body) {
		return bad()
	}
	for _, ch := range body {
		if isASCII && ch > 127 || unicode.IsControl(ch) && ch != '\t' && ch != '\r' && ch != '\n' {
			return bad()
		}
	}
	return body, nil
}

func mailDecodeLiteralBase64(source string) (string, error) {
	normalized := source
	if strings.ContainsAny(source, "\r\n") {
		// A single final terminator is not part of the encoded content.
		// Wrapping, when present, requires uniform LF or CRLF and exactly
		// 76 characters on every non-final physical line.
		if strings.HasSuffix(source, "\r") {
			return "", al.Reject(al.Invalid)
		}
		var style string
		var joined strings.Builder
		rest := source
		for {
			line, next, newline := strings.Cut(rest, "\n")
			if !newline && line == "" {
				break
			}
			if newline {
				current := "lf"
				if strings.HasSuffix(line, "\r") {
					line = strings.TrimSuffix(line, "\r")
					current = "crlf"
				}
				if style != "" && style != current {
					return "", al.Reject(al.Invalid)
				}
				style = current
			}
			if len(line) == 0 || len(line) > 76 || newline && next != "" && len(line) != 76 || strings.ContainsRune(line, '\r') {
				return "", al.Reject(al.Invalid)
			}
			if len(line) > base64.StdEncoding.EncodedLen(mailPlainMaxBody)-joined.Len() {
				return "", al.Reject(al.Limit)
			}
			joined.WriteString(line)
			if !newline || next == "" {
				break
			}
			rest = next
		}
		normalized = joined.String()
	}
	if len(normalized) > base64.StdEncoding.EncodedLen(mailPlainMaxBody) {
		return "", al.Reject(al.Limit)
	}
	wire, e := base64.StdEncoding.Strict().DecodeString(normalized)
	if e != nil || base64.StdEncoding.EncodeToString(wire) != normalized {
		return "", al.Reject(al.Invalid)
	}
	if len(wire) > mailPlainMaxBody {
		return "", al.Reject(al.Limit)
	}
	return string(wire), nil
}
