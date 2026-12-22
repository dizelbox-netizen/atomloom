package std

import (
	"context"
	"encoding/base64"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const windows1251MaxBytes = 256 << 10

// Mapping for the 0x80–0xBF range. Zero marks the undefined byte 0x98;
// Cyrillic capitals/lowercase at 0xC0–0xFF are contiguous in Unicode.
// The table was assembled from the local iconv CP1251 mapping.
var windows1251Middle = [64]rune{
	0x0402, 0x0403, 0x201a, 0x0453, 0x201e, 0x2026, 0x2020, 0x2021,
	0x20ac, 0x2030, 0x0409, 0x2039, 0x040a, 0x040c, 0x040b, 0x040f,
	0x0452, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014,
	0x0000, 0x2122, 0x0459, 0x203a, 0x045a, 0x045c, 0x045b, 0x045f,
	0x00a0, 0x040e, 0x045e, 0x0408, 0x00a4, 0x0490, 0x00a6, 0x00a7,
	0x0401, 0x00a9, 0x0404, 0x00ab, 0x00ac, 0x00ad, 0x00ae, 0x0407,
	0x00b0, 0x00b1, 0x0406, 0x0456, 0x0491, 0x00b5, 0x00b6, 0x00b7,
	0x0451, 0x2116, 0x0454, 0x00bb, 0x0458, 0x0405, 0x0455, 0x0457,
}

func registerWindows1251Decode(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "encoding.windows1251_decode", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String}, Output: al.String, Effect: al.Pure,
		},
		Apply: decodeWindows1251Text,
	})
}

func decodeWindows1251Text(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	encoded := in["data"].(string)
	if len(encoded) > base64.StdEncoding.EncodedLen(windows1251MaxBytes) {
		return nil, al.Reject(al.Limit)
	}
	// As in utf16_decode, strict padding bits plus byte-for-byte recoding
	// reject the line breaks otherwise accepted by Go's base64 decoder.
	src, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(src) != encoded {
		return bad()
	}
	if len(src) > windows1251MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0, len(src))
	for j, b := range src {
		if j%4096 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch {
		case b < 0x80:
			out = append(out, b)
		case b < 0xc0:
			r := windows1251Middle[b-0x80]
			if r == 0 {
				return bad()
			}
			out = utf8.AppendRune(out, r)
		default:
			out = utf8.AppendRune(out, 0x0410+rune(b-0xc0))
		}
	}
	text := string(out)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return text, nil
}
