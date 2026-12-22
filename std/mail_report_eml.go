package std

import (
	"encoding/base64"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mailReportSubjectBytes = 160
	mailReportBodyBytes    = 64 << 10
	mailReportWireBytes    = 100 << 10
	// 39 source bytes become 52 Base64 bytes. With RFC2047 delimiters
	// and the first field prefix the physical line stays under 76.
	mailReportWordBytes = 39
)

func registerMailReportEML(r *al.Registry) error {
	return add(r, "mail.encode_plain_report_eml", al.Ports{"subject": al.String, "body": al.String}, al.String, encodeMailReportEML)
}

func mailReportContentValid(s string, body bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(body && (r == '\t' || r == '\n')) {
			return false
		}
	}
	return true
}

func encodeMailReportEML(in al.Inputs) (any, error) {
	subject, body := in["subject"].(string), in["body"].(string)
	if len(subject) > mailReportSubjectBytes || len(body) > mailReportBodyBytes {
		return nil, al.Reject(al.Limit)
	}
	if strings.TrimSpace(subject) == "" || !mailReportContentValid(subject, false) || !mailReportContentValid(body, true) {
		return nil, al.Reject(al.Invalid)
	}
	if len(body)+strings.Count(body, "\n") > mailReportBodyBytes {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("Subject: ")
	for subject != "" {
		n := min(len(subject), mailReportWordBytes)
		for n < len(subject) && !utf8.RuneStart(subject[n]) {
			n--
		}
		out.WriteString("=?UTF-8?B?")
		out.WriteString(base64.StdEncoding.EncodeToString([]byte(subject[:n])))
		out.WriteString("?=")
		subject = subject[n:]
		if subject != "" {
			out.WriteString("\r\n ")
		}
	}
	out.WriteString("\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	canonical := strings.ReplaceAll(body, "\n", "\r\n")
	payload := base64.StdEncoding.EncodeToString([]byte(canonical))
	for payload != "" {
		n := min(76, len(payload))
		out.WriteString(payload[:n])
		out.WriteString("\r\n")
		payload = payload[n:]
	}
	if out.Len() > mailReportWireBytes {
		return nil, al.Reject(al.Limit)
	}
	return out.String(), nil
}
