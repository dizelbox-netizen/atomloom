package std

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMailDecodePlainBody(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(s string) (any, error) {
		return c.Invoke(context.Background(), "mail.decode_plain_text_body@1.0.0", al.Inputs{"message": s}, al.Limits{})
	}
	const common = "MIME-Version: 1.0\r\nContent-Type: text/plain;\r\n charset=\"UTF-8\"\r\n"
	const body = "Киров 🚦\r\n\tSYNTHETIC <literal>\n Subject: literal, not a header\r"
	enc := base64.StdEncoding.EncodeToString
	b64text := strings.Repeat("Киров 🚦\r\n", 24)
	raw := enc([]byte(b64text))
	var wrapped strings.Builder
	for len(raw) > 76 {
		wrapped.WriteString(raw[:76] + "\r\n")
		raw = raw[76:]
	}
	wrapped.WriteString(raw + "\r\n")
	for _, tc := range []struct{ wire, want string }{
		{common + "Content-Disposition: INLINE\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + body, body},
		{common + "Content-Transfer-Encoding: base64\r\n\r\n" + enc([]byte(body)), body},
		{common + "Content-Transfer-Encoding: BASE64\r\n\r\n" + wrapped.String(), b64text},
		{"Content-Type: Text/Plain; charset=US-ASCII\n\n leading\r\nend\n", " leading\r\nend\n"},
		{common + "\r\n", ""}, {common + "Content-Transfer-Encoding: base64\r\n\r\n", ""},
	} {
		if v, e := call(tc.wire); e != nil || v != tc.want {
			t.Fatal(v, e, tc.want)
		}
	}
	for _, tc := range []struct {
		bad  string
		code al.Code
	}{
		{"Subject: Synthetic\n\nbody", al.Invalid},
		{"Content-Type: text/plain\n\nbody", al.Invalid},
		{"Content-Type: text/plain; charset=UTF-8; charset=UTF-8\n\nbody", al.Invalid},
		{"Content-Type: text/plain; charset*=utf-8''UTF-8\n\nbody", al.Invalid},
		{"Content-Type: text/plain; charset=UTF-8; name=note.txt\n\nbody", al.Invalid},
		{"Content-Type: multipart/alternative; boundary=sample\n\nbody", al.Invalid},
		{"Content-Type: text/html; charset=UTF-8\n\nbody", al.Invalid},
		{"Content-Type: text/plain; charset=US-ASCII\nContent-Transfer-Encoding: 8bit\n\nЖ", al.Invalid},
		{common + "\r\n" + body, al.Invalid},
		{common + "Content-Transfer-Encoding: 7bit\r\n\r\n\x00", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\n/w==", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\nYR==", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\nY Q==", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\nYQ==\r", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\n" + strings.Repeat("YQ==", 19) + "\r\nYQ==\n", al.Invalid},
		{common + "Content-Transfer-Encoding: base64\r\n\r\nYQ==\n\n", al.Invalid},
		{common + "Content-Transfer-Encoding: quoted-printable\r\n\r\n", al.Invalid},
		{common + "Content-Encoding: gzip\r\n\r\n", al.Invalid},
		{common + "Content-Disposition: attachment\r\n\r\n", al.Invalid},
		{common + "Content-Disposition: inline; filename=sample\r\n\r\n", al.Invalid},
		{common + "Content-Transfer-Encoding: 8bit\r\ncontent-transfer-encoding: 8bit\r\n\r\n", al.Conflict},
		{common + "Content-Disposition: inline\r\ncontent-disposition: inline\r\n\r\n", al.Conflict},
		{common + "MIME-Version: 1.0\r\n\r\n", al.Conflict},
		{common + "Content-Type: text/plain; charset=UTF-8\r\n\r\n", al.Conflict},
		{common + "\n", al.Invalid},
		{common + "\r\n" + strings.Repeat("a", mailPlainMaxBody+1), al.Limit},
		{common + "Content-Transfer-Encoding: base64\r\n\r\n" + enc([]byte(strings.Repeat("a", mailPlainMaxBody+1))), al.Limit},
	} {
		if v, e := call(tc.bad + ""); v != nil || !al.Is(e, tc.code) || strings.Contains(e.Error(), "SYNTHETIC") {
			t.Fatal(v, e, tc.code)
		}
	}
}
