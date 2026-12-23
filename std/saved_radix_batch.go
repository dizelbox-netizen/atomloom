package std

import (
	"context"
	"encoding/base32"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"strings"
	"unicode/utf8"
)

const savedRadixCap = 64 << 10
const savedBase58Cap = 4096
const savedBase58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func registerSavedRadixBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.base32_encode_bytes", "data", savedB32Encode},
		{"encoding.base32_decode_bytes", "text", savedB32Decode},
		{"encoding.base58btc_encode_bytes", "data", savedB58Encode},
		{"encoding.base58btc_decode_bytes", "text", savedB58Decode},
		{"encoding.windows1252_encode", "text", savedCP1252Encode},
		{"encoding.windows1252_decode", "data", savedCP1252Decode},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: al.String, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedRadixRaw(ctx context.Context, in al.Inputs, cap int) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(cap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > cap {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return b, nil
}
func savedRadixText(ctx context.Context, in al.Inputs, cap int) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > cap {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func savedRadixResult(ctx context.Context, s string) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return s, nil
}
func savedB32Encode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedRadixRaw(ctx, in, savedRadixCap)
	if e != nil {
		return nil, e
	}
	return savedRadixResult(ctx, base32.StdEncoding.EncodeToString(b))
}
func savedB32Decode(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedRadixText(ctx, in, base32.StdEncoding.EncodedLen(savedRadixCap))
	if e != nil {
		return nil, e
	}
	b, e := base32.StdEncoding.DecodeString(s)
	if e != nil || base32.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedRadixCap {
		return nil, al.Reject(al.Limit)
	}
	return savedRadixResult(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedB58Encode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedRadixRaw(ctx, in, savedBase58Cap)
	if e != nil {
		return nil, e
	}
	zero := 0
	for zero < len(b) && b[zero] == 0 {
		zero++
	}
	var n, rem big.Int
	n.SetBytes(b)
	radix := big.NewInt(58)
	out := make([]byte, 0, len(b)*138/100+1)
	for n.Sign() != 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n.QuoRem(&n, radix, &rem)
		out = append(out, savedBase58Alphabet[rem.Int64()])
	}
	for i := 0; i < zero; i++ {
		out = append(out, '1')
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return savedRadixResult(ctx, string(out))
}
func savedB58Decode(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedRadixText(ctx, in, savedBase58Cap*138/100+1)
	if e != nil {
		return nil, e
	}
	zero := 0
	for zero < len(s) && s[zero] == '1' {
		zero++
	}
	if zero > savedBase58Cap {
		return nil, al.Reject(al.Limit)
	}
	var n, digit big.Int
	radix := big.NewInt(58)
	for i := zero; i < len(s); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := strings.IndexByte(savedBase58Alphabet, s[i])
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		n.Mul(&n, radix)
		digit.SetInt64(int64(v))
		n.Add(&n, &digit)
		if (n.BitLen()+7)/8 > savedBase58Cap-zero {
			return nil, al.Reject(al.Limit)
		}
	}
	b := append(make([]byte, zero), n.Bytes()...)
	return savedRadixResult(ctx, base64.StdEncoding.EncodeToString(b))
}

// Windows-1252 middle range, sentinel -1 for undefined bytes 81,8D,8F,90,9D.
var savedCP1252Middle = [32]rune{
	0x20ac, -1, 0x201a, 0x0192, 0x201e, 0x2026, 0x2020, 0x2021,
	0x02c6, 0x2030, 0x0160, 0x2039, 0x0152, -1, 0x017d, -1,
	-1, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014,
	0x02dc, 0x2122, 0x0161, 0x203a, 0x0153, -1, 0x017e, 0x0178,
}

func savedCP1252Decode(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedRadixRaw(ctx, in, savedRadixCap)
	if e != nil {
		return nil, e
	}
	var out strings.Builder
	for _, v := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := rune(v)
		if v >= 0x80 && v < 0xa0 {
			r = savedCP1252Middle[v-0x80]
			if r < 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		out.WriteRune(r)
	}
	return savedRadixResult(ctx, out.String())
}
func savedCP1252Encode(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedRadixText(ctx, in, savedRadixCap)
	if e != nil {
		return nil, e
	}
	reverse := map[rune]byte{}
	for i, v := range savedCP1252Middle {
		if v >= 0 {
			reverse[v] = byte(i + 0x80)
		}
	}
	b := make([]byte, 0, len(s))
	for _, v := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v < 128 || v >= 0xa0 && v <= 0xff {
			b = append(b, byte(v))
		} else {
			c, ok := reverse[v]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			b = append(b, c)
		}
	}
	return savedRadixResult(ctx, base64.StdEncoding.EncodeToString(b))
}
