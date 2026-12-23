package std

import (
	"bytes"
	"compress/flate"
	"compress/lzw"
	"context"
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"strings"
)

const savedCADataCap = 256 << 10
const savedCADeflateCap = savedCADataCap + 4096
const savedCALZWCap = 2*savedCADataCap + 1024
const savedCAArmorCap = 400 << 10

func registerSavedCompressionArmor(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.deflate_raw_decode_bytes", al.Ports{"bytes_base64": al.String, "expected_size": al.Int}, al.String, savedDeflateRead},
		{"encoding.deflate_raw_encode_bytes", al.Ports{"bytes_base64": al.String, "level": al.Int}, al.String, savedDeflateWrite},
		{"encoding.lzw_raw_decode_bytes", al.Ports{"bytes_base64": al.String, "expected_size": al.Int, "bit_order": al.String, "literal_width": al.Int}, al.String, savedLZWRead},
		{"encoding.lzw_raw_encode_bytes", al.Ports{"bytes_base64": al.String, "bit_order": al.String, "literal_width": al.Int}, al.String, savedLZWWrite},
		{"encoding.openpgp_armor_decode_bytes", al.Ports{"text": al.String}, al.Object, savedPGPArmorRead},
		{"encoding.openpgp_armor_encode_bytes", al.Ports{"document": al.Object}, al.String, savedPGPArmorWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedCABytes(v any, cap int) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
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
	return b, nil
}
func savedCAOut(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func savedCAExpected(in al.Inputs) (int, error) {
	n, ok := in["expected_size"].(int64)
	if !ok || n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	if n > savedCADataCap {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func savedCADecompress(ctx context.Context, decoder io.ReadCloser, src *bytes.Reader, expected int) (any, error) {
	defer decoder.Close()
	out := make([]byte, 0, expected)
	var chunk [8192]byte
	bad := al.Reject(al.Invalid)
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, e := decoder.Read(chunk[:])
		if n > expected-len(out) {
			return nil, bad
		}
		out = append(out, chunk[:n]...)
		if e == io.EOF {
			break
		}
		if e != nil || n == 0 {
			return nil, bad
		}
	}
	if len(out) != expected || src.Len() != 0 {
		return nil, bad
	}
	return savedCAOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedCACompress(ctx context.Context, encoder io.WriteCloser, buf *bytes.Buffer, data []byte, cap int) (any, error) {
	for len(data) > 0 {
		if ctx.Err() != nil {
			_ = encoder.Close()
			return nil, al.Reject(al.Canceled)
		}
		n := len(data)
		if n > 8192 {
			n = 8192
		}
		w, e := encoder.Write(data[:n])
		if e != nil || w != n {
			_ = encoder.Close()
			return nil, al.Reject(al.Invalid)
		}
		if buf.Len() > cap {
			_ = encoder.Close()
			return nil, al.Reject(al.Limit)
		}
		data = data[n:]
	}
	if e := encoder.Close(); e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if buf.Len() > cap {
		return nil, al.Reject(al.Limit)
	}
	return savedCAOut(ctx, base64.StdEncoding.EncodeToString(buf.Bytes()))
}
func savedDeflateRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	n, e := savedCAExpected(in)
	if e != nil {
		return nil, e
	}
	b, e := savedCABytes(in["bytes_base64"], savedCADeflateCap)
	if e != nil {
		return nil, e
	}
	src := bytes.NewReader(b)
	return savedCADecompress(ctx, flate.NewReader(src), src, n)
}
func savedDeflateWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	level, ok := in["level"].(int64)
	if !ok || len(in) != 2 || level < -2 || level > 9 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedCABytes(in["bytes_base64"], savedCADataCap)
	if e != nil {
		return nil, e
	}
	var buf bytes.Buffer
	encoder, e := flate.NewWriter(&buf, int(level))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return savedCACompress(ctx, encoder, &buf, b, savedCADeflateCap)
}
func savedCALZWOptions(in al.Inputs) (lzw.Order, int, error) {
	order, ok := in["bit_order"].(string)
	w, wok := in["literal_width"].(int64)
	if !ok || !wok || w < 2 || w > 8 {
		return 0, 0, al.Reject(al.Invalid)
	}
	switch order {
	case "lsb":
		return lzw.LSB, int(w), nil
	case "msb":
		return lzw.MSB, int(w), nil
	}
	return 0, 0, al.Reject(al.Invalid)
}
func savedLZWRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	order, w, e := savedCALZWOptions(in)
	if e != nil {
		return nil, e
	}
	n, e := savedCAExpected(in)
	if e != nil {
		return nil, e
	}
	b, e := savedCABytes(in["bytes_base64"], savedCALZWCap)
	if e != nil {
		return nil, e
	}
	src := bytes.NewReader(b)
	return savedCADecompress(ctx, lzw.NewReader(src, order, w), src, n)
}
func savedLZWWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	order, w, e := savedCALZWOptions(in)
	if e != nil {
		return nil, e
	}
	b, e := savedCABytes(in["bytes_base64"], savedCADataCap)
	if e != nil {
		return nil, e
	}
	for _, v := range b {
		if int(v) >= 1<<w {
			return nil, al.Reject(al.Invalid)
		}
	}
	var buf bytes.Buffer
	return savedCACompress(ctx, lzw.NewWriter(&buf, order, w), &buf, b, savedCALZWCap)
}
func savedCAPGPLabel(s string) bool {
	return s == "PGP MESSAGE" || s == "PGP SIGNATURE" || s == "PGP PUBLIC KEY BLOCK"
}
func savedCAPGPHeader(name, value string) bool {
	if name != "Version" && name != "Comment" && name != "Charset" && name != "Hash" {
		return false
	}
	if len(value) > 1024 || strings.HasPrefix(value, " ") || strings.HasSuffix(value, " ") {
		return false
	}
	for _, c := range []byte(value) {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
func savedCAPGPCRC(b []byte) []byte {
	crc := uint32(0xb704ce)
	for _, c := range b {
		crc ^= uint32(c) << 16
		for i := 0; i < 8; i++ {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864cfb
			}
		}
	}
	return []byte{byte(crc >> 16), byte(crc >> 8), byte(crc)}
}
func savedPGPArmorRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedCAArmorCap {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 5 || !strings.HasPrefix(lines[0], "-----BEGIN ") || !strings.HasSuffix(lines[0], "-----") {
		return nil, bad
	}
	label := strings.TrimSuffix(strings.TrimPrefix(lines[0], "-----BEGIN "), "-----")
	if !savedCAPGPLabel(label) || lines[len(lines)-1] != "-----END "+label+"-----" {
		return nil, bad
	}
	headers := []any{}
	at := 1
	for at < len(lines)-1 && lines[at] != "" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, v, ok := strings.Cut(lines[at], ": ")
		if !ok || !savedCAPGPHeader(k, v) {
			return nil, bad
		}
		headers = append(headers, al.Inputs{"name": k, "value": v})
		if len(headers) > 32 {
			return nil, al.Reject(al.Limit)
		}
		at++
	}
	if at >= len(lines)-3 || lines[at] != "" {
		return nil, bad
	}
	at++
	var body strings.Builder
	last := len(lines) - 2
	for i := at; i < last; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line := lines[i]
		if len(line) == 0 || len(line) > 64 || len(line)%4 != 0 || i < last-1 && (len(line) != 64 || strings.ContainsRune(line, '=')) {
			return nil, bad
		}
		body.WriteString(line)
	}
	crcLine := lines[last]
	if len(crcLine) != 5 || crcLine[0] != '=' {
		return nil, bad
	}
	crc, e := base64.StdEncoding.Strict().DecodeString(crcLine[1:])
	if e != nil || len(crc) != 3 || base64.StdEncoding.EncodeToString(crc) != crcLine[1:] {
		return nil, bad
	}
	raw, e := savedCABytes(body.String(), savedCADataCap)
	if e != nil {
		return nil, e
	}
	if len(raw) == 0 || !bytes.Equal(crc, savedCAPGPCRC(raw)) {
		return nil, bad
	}
	return savedCAOut(ctx, al.Inputs{"label": label, "headers": headers, "body_base64": body.String()})
}
func savedPGPArmorWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 3 {
		return nil, bad
	}
	label, lok := d["label"].(string)
	headers, hok := d["headers"].([]any)
	if !lok || !hok || !savedCAPGPLabel(label) {
		return nil, bad
	}
	if len(headers) > 32 {
		return nil, al.Reject(al.Limit)
	}
	body, e := savedCABytes(d["body_base64"], savedCADataCap)
	if e != nil {
		return nil, e
	}
	if len(body) == 0 {
		return nil, bad
	}
	var out strings.Builder
	out.WriteString("-----BEGIN " + label + "-----\n")
	for _, raw := range headers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		h, ok := raw.(al.Inputs)
		if !ok || len(h) != 2 {
			return nil, bad
		}
		k, kok := h["name"].(string)
		v, vok := h["value"].(string)
		if !kok || !vok || !savedCAPGPHeader(k, v) {
			return nil, bad
		}
		out.WriteString(k + ": " + v + "\n")
	}
	out.WriteByte('\n')
	s := base64.StdEncoding.EncodeToString(body)
	for len(s) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := len(s)
		if n > 64 {
			n = 64
		}
		out.WriteString(s[:n] + "\n")
		s = s[n:]
	}
	out.WriteString("=" + base64.StdEncoding.EncodeToString(savedCAPGPCRC(body)) + "\n-----END " + label + "-----\n")
	if out.Len() > savedCAArmorCap {
		return nil, al.Reject(al.Limit)
	}
	return savedCAOut(ctx, out.String())
}
