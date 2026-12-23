package std

import (
	"context"
	"encoding/ascii85"
	"encoding/base64"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"unicode/utf8"
)

const savedWriterBytes = 64 << 10

func registerSavedEncodingWriters(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.utf32_encode", al.Ports{"text": al.String, "endian": al.String}, writeSavedUTF32},
		{"encoding.windows1251_encode", al.Ports{"text": al.String}, writeSavedCP1251},
		{"encoding.ascii85_encode_bytes", al.Ports{"data": al.String}, writeSavedASCII85},
		{"encoding.hex_encode_bytes", al.Ports{"data": al.String}, writeSavedHex},
		{"encoding.hex_decode_bytes", al.Ports{"text": al.String}, readSavedHex},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: al.String, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func writerRaw(in al.Inputs) ([]byte, error) {
	s := in["data"].(string)
	if len(s) > base64.StdEncoding.EncodedLen(savedWriterBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := savedByteDecode(s)
	if e != nil {
		return nil, e
	}
	if len(b) > savedWriterBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func writerText(in al.Inputs) (string, error) {
	s := in["text"].(string)
	if len(s) > savedWriterBytes {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}
func writeSavedUTF32(ctx context.Context, in al.Inputs) (any, error) {
	s, e := writerText(in)
	if e != nil {
		return nil, e
	}
	order, ok := savedByteEndian(in["endian"].(string))
	if !ok {
		return bad()
	}
	n := utf8.RuneCountInString(s)
	if n > (savedWriterBytes-4)/4 {
		return nil, al.Reject(al.Limit)
	}
	b := make([]byte, 4, 4*(n+1))
	order.PutUint32(b, 0xfeff)
	for _, r := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var word [4]byte
		order.PutUint32(word[:], uint32(r))
		b = append(b, word[:]...)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}
func writeSavedCP1251(ctx context.Context, in al.Inputs) (any, error) {
	s, e := writerText(in)
	if e != nil {
		return nil, e
	}
	reverse := make(map[rune]byte, len(windows1251Middle))
	for i, r := range windows1251Middle {
		if r != 0 {
			reverse[r] = byte(0x80 + i)
		}
	}
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch {
		case r < 128:
			b = append(b, byte(r))
		case r >= 0x0410 && r <= 0x044f:
			b = append(b, byte(0xc0+(r-0x0410)))
		default:
			v, ok := reverse[r]
			if !ok {
				return bad()
			}
			b = append(b, v)
		}
	}
	return base64.StdEncoding.EncodeToString(b), nil
}
func writeSavedASCII85(_ context.Context, in al.Inputs) (any, error) {
	b, e := writerRaw(in)
	if e != nil {
		return nil, e
	}
	out := make([]byte, ascii85.MaxEncodedLen(len(b))+4)
	copy(out, "<~")
	n := ascii85.Encode(out[2:], b)
	copy(out[2+n:], "~>")
	return string(out[:4+n]), nil
}
func writeSavedHex(_ context.Context, in al.Inputs) (any, error) {
	b, e := writerRaw(in)
	if e != nil {
		return nil, e
	}
	return hex.EncodeToString(b), nil
}
func readSavedHex(ctx context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > 2*savedWriterBytes {
		return nil, al.Reject(al.Limit)
	}
	if len(s)%2 != 0 {
		return bad()
	}
	for i := 0; i < len(s); i++ {
		if i%4096 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return bad()
		}
	}
	b, e := hex.DecodeString(s)
	if e != nil {
		return bad()
	}
	return base64.StdEncoding.EncodeToString(b), nil
}
