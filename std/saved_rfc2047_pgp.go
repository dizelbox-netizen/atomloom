package std

import (
	"context"
	"encoding/base64"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedFormatsWave47(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_rfc2047_utf8_b_words", al.Ports{"text": al.String}, savedWave47WordsRead},
		{"file.encode_rfc2047_utf8_b_words", al.Ports{"value": al.String}, savedWave47WordsWrite},
		{"file.decode_openpgp_message_armor_crc24", al.Ports{"text": al.String}, savedWave47ArmorRead},
		{"file.encode_openpgp_message_armor_crc24", al.Ports{"data": al.String}, savedWave47ArmorWrite},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.String, Effect: al.Pure}, Apply: a.fn}); err != nil {
			return err
		}
	}
	return nil
}

const savedWave47WordStart = "=?UTF-8?B?"
const savedWave47WordEnd = "?="

// A 45-byte maximum payload yields 60 Base64 characters and 72 ASCII
// characters including the fixed wrapper. Never split a UTF-8 character.
func savedWave47Words(ctx context.Context, value string) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	if len(value) > savedLegacyWriterCap {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(value) {
		return "", al.Reject(al.Invalid)
	}
	for _, c := range value {
		if ctx.Err() != nil {
			return "", al.Reject(al.Canceled)
		}
		if c < 32 || c == 127 || c == utf8.RuneError {
			return "", al.Reject(al.Invalid)
		}
	}
	var out strings.Builder
	count := 0
	for len(value) > 0 {
		if ctx.Err() != nil {
			return "", al.Reject(al.Canceled)
		}
		if count >= 4096 {
			return "", al.Reject(al.Limit)
		}
		n := min(45, len(value))
		for n < len(value) && !utf8.RuneStart(value[n]) {
			n--
		}
		if count > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(savedWave47WordStart)
		out.WriteString(base64.StdEncoding.EncodeToString([]byte(value[:n])))
		out.WriteString(savedWave47WordEnd)
		if out.Len() > savedLegacyWriterCap {
			return "", al.Reject(al.Limit)
		}
		value = value[n:]
		count++
	}
	return out.String(), nil
}

func savedWave47WordsWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	value, ok := in["value"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	s, e := savedWave47Words(ctx, value)
	if e != nil {
		return nil, e
	}
	return savedLegacyWriterText(ctx, s)
}
func savedWave47WordsRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if s == "" {
		return savedLegacyWriterText(ctx, "")
	}
	words := strings.Split(s, " ")
	if len(words) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	for _, w := range words {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !strings.HasPrefix(w, savedWave47WordStart) || !strings.HasSuffix(w, savedWave47WordEnd) || len(w) <= len(savedWave47WordStart)+len(savedWave47WordEnd) || len(w) > 75 {
			return nil, bad
		}
		b, e := savedLegacyWriterBytes(w[len(savedWave47WordStart) : len(w)-len(savedWave47WordEnd)])
		if e != nil {
			return nil, e
		}
		if len(b) == 0 || len(b) > 45 || !utf8.Valid(b) {
			return nil, bad
		}
		out.Write(b)
	}
	// Enforce our canonical maximal codepoint-aware packing, strict uppercase B,
	// canonical padding and a single space between adjacent encoded words.
	again, e := savedWave47Words(ctx, out.String())
	if e != nil {
		return nil, e
	}
	if again != s {
		return nil, bad
	}
	return savedLegacyWriterText(ctx, out.String())
}

const savedWave47ArmorStart = "-----BEGIN PGP MESSAGE-----\n\n"
const savedWave47ArmorEnd = "-----END PGP MESSAGE-----\n"

func savedWave47CRC24(ctx context.Context, b []byte) ([3]byte, error) {
	crc := uint32(0xb704ce)
	for _, x := range b {
		if ctx.Err() != nil {
			return [3]byte{}, al.Reject(al.Canceled)
		}
		crc ^= uint32(x) << 16
		for i := 0; i < 8; i++ {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864cfb
			}
		}
	}
	return [3]byte{byte(crc >> 16), byte(crc >> 8), byte(crc)}, nil
}
func savedWave47Armor(ctx context.Context, b []byte) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	if len(b) == 0 {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > savedLegacyWriterCap {
		return "", al.Reject(al.Limit)
	}
	data := base64.StdEncoding.EncodeToString(b)
	if len(savedWave47ArmorStart)+len(data)+(len(data)+63)/64+6+len(savedWave47ArmorEnd) > savedLegacyWriterCap {
		return "", al.Reject(al.Limit)
	}
	crc, e := savedWave47CRC24(ctx, b)
	if e != nil {
		return "", e
	}
	var out strings.Builder
	out.WriteString(savedWave47ArmorStart)
	for i := 0; i < len(data); i += 64 {
		if ctx.Err() != nil {
			return "", al.Reject(al.Canceled)
		}
		out.WriteString(data[i:min(i+64, len(data))])
		out.WriteByte('\n')
	}
	out.WriteByte('=')
	out.WriteString(base64.StdEncoding.EncodeToString(crc[:]))
	out.WriteByte('\n')
	out.WriteString(savedWave47ArmorEnd)
	return out.String(), nil
}
func savedWave47ArmorWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	s, e := savedWave47Armor(ctx, b)
	if e != nil {
		return nil, e
	}
	return savedLegacyWriterText(ctx, s)
}
func savedWave47ArmorRead(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if !strings.HasPrefix(s, savedWave47ArmorStart) || !strings.HasSuffix(s, savedWave47ArmorEnd) {
		return nil, bad
	}
	body := s[len(savedWave47ArmorStart) : len(s)-len(savedWave47ArmorEnd)]
	if len(body) < 7 || body[len(body)-6] != '=' || body[len(body)-1] != '\n' || body[len(body)-7] != '\n' {
		return nil, bad
	}
	data := body[:len(body)-7]
	if data == "" {
		return nil, bad
	}
	lines := strings.Split(data, "\n")
	var joined strings.Builder
	for i, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(l) == 0 || len(l) > 64 || i < len(lines)-1 && len(l) != 64 {
			return nil, bad
		}
		joined.WriteString(l)
	}
	b, e := savedLegacyWriterBytes(joined.String())
	if e != nil {
		return nil, e
	}
	again, e := savedWave47Armor(ctx, b)
	if e != nil {
		return nil, e
	}
	// Exact recomputed CRC24 and canonical folding/padding/header.
	if again != s {
		return nil, bad
	}
	return savedLegacyWriterEncoded(ctx, b)
}
