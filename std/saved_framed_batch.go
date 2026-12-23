package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"strconv"
	"strings"
)

const savedFramedCap = 256 << 10

func registerSavedFramedBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_mboxrd_messages", "bytes_base64", al.String, al.Records, savedMBoxRead},
		{"file.encode_mboxrd_messages", "records", al.Records, al.String, savedMBoxWrite},
		{"file.decode_aiff_pcm16_samples", "bytes_base64", al.String, al.Object, savedAIFFRead},
		{"file.encode_aiff_pcm16_samples", "audio", al.Object, al.String, savedAIFFWrite},
		{"file.decode_netstring_sequence", "bytes_base64", al.String, al.Array, savedNetstringsRead},
		{"file.encode_netstring_sequence", "items", al.Array, al.String, savedNetstringsWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedFramedBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedFramedCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedFramedCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedFramedOut(ctx context.Context, v any) (any, error) {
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
func savedMBoxEnvelope(s string) bool {
	if len(s) > 1024 || !strings.HasPrefix(s, "From ") {
		return false
	}
	rest := s[5:]
	sender, date, ok := strings.Cut(rest, " ")
	if !ok || sender == "" || strings.TrimSpace(date) != date || date == "" {
		return false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
func savedMBoxQuoteKind(line []byte) bool {
	i := 0
	for i < len(line) && line[i] == '>' {
		i++
	}
	return bytes.HasPrefix(line[i:], []byte("From "))
}
func savedMBoxRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedFramedBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) == 0 {
		return savedFramedOut(ctx, []any{})
	}
	if b[len(b)-1] != '\n' || bytes.ContainsRune(b, '\r') {
		return nil, bad
	}
	out := []any{}
	envelope := ""
	var payload bytes.Buffer
	lines := 0
	flush := func() error {
		if envelope == "" || payload.Len() == 0 {
			return bad
		}
		if len(out) >= 4096 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"envelope": envelope, "message_base64": base64.StdEncoding.EncodeToString(payload.Bytes())})
		payload.Reset()
		return nil
	}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := bytes.IndexByte(b, '\n')
		line := b[:i]
		b = b[i+1:]
		lines++
		if lines > 32768 {
			return nil, al.Reject(al.Limit)
		}
		if bytes.HasPrefix(line, []byte("From ")) {
			if envelope != "" {
				if e := flush(); e != nil {
					return nil, e
				}
			}
			envelope = string(line)
			if !savedMBoxEnvelope(envelope) {
				return nil, bad
			}
			continue
		}
		if envelope == "" {
			return nil, bad
		}
		if len(line) > 0 && line[0] == '>' && savedMBoxQuoteKind(line) {
			line = line[1:]
		}
		payload.Write(line)
		payload.WriteByte('\n')
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return savedFramedOut(ctx, out)
}
func savedMBoxWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if len(in) != 1 || !ok {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out bytes.Buffer
	lines := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		env, eok := r["envelope"].(string)
		if !eok || !savedMBoxEnvelope(env) {
			return nil, bad
		}
		b, e := savedFramedBytes(r["message_base64"])
		if e != nil {
			return nil, e
		}
		if len(b) == 0 || b[len(b)-1] != '\n' || bytes.ContainsRune(b, '\r') {
			return nil, bad
		}
		out.WriteString(env)
		out.WriteByte('\n')
		lines++
		if lines > 32768 {
			return nil, al.Reject(al.Limit)
		}
		for len(b) > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			i := bytes.IndexByte(b, '\n')
			line := b[:i]
			b = b[i+1:]
			if savedMBoxQuoteKind(line) {
				out.WriteByte('>')
			}
			out.Write(line)
			out.WriteByte('\n')
			lines++
			if lines > 32768 || out.Len() > savedFramedCap {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return savedFramedOut(ctx, base64.StdEncoding.EncodeToString(out.Bytes()))
}
func savedAIFFRate(b []byte) (int64, bool) {
	exponent := binary.BigEndian.Uint16(b[:2])
	mantissa := binary.BigEndian.Uint64(b[2:10])
	if exponent < 16383 || exponent > 16401 || mantissa>>63 != 1 {
		return 0, false
	}
	shift := uint(63 - int(exponent-16383))
	if mantissa&((uint64(1)<<shift)-1) != 0 {
		return 0, false
	}
	rate := mantissa >> shift
	if rate == 0 || rate > 384000 {
		return 0, false
	}
	return int64(rate), true
}
func savedAIFFRateBytes(rate uint64) []byte {
	n := bits.Len64(rate) - 1
	b := binary.BigEndian.AppendUint16(nil, uint16(16383+n))
	return binary.BigEndian.AppendUint64(b, rate<<uint(63-n))
}
func savedAIFFRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedFramedBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 54 || string(b[:4]) != "FORM" || string(b[8:12]) != "AIFF" || uint64(binary.BigEndian.Uint32(b[4:8]))+8 != uint64(len(b)) || string(b[12:16]) != "COMM" || binary.BigEndian.Uint32(b[16:20]) != 18 {
		return nil, bad
	}
	channels := uint64(binary.BigEndian.Uint16(b[20:22]))
	frames := uint64(binary.BigEndian.Uint32(b[22:26]))
	rate, ok := savedAIFFRate(b[28:38])
	if !ok || channels == 0 || channels > 8 || binary.BigEndian.Uint16(b[26:28]) != 16 || string(b[38:42]) != "SSND" {
		return nil, bad
	}
	n := frames * channels
	if n > 16384 {
		return nil, al.Reject(al.Limit)
	}
	if uint64(binary.BigEndian.Uint32(b[42:46])) != 8+n*2 || binary.BigEndian.Uint32(b[46:50]) != 0 || binary.BigEndian.Uint32(b[50:54]) != 0 || uint64(len(b)) != 54+n*2 {
		return nil, bad
	}
	samples := make([]any, 0, n)
	for i := 54; i < len(b); i += 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		samples = append(samples, int64(int16(binary.BigEndian.Uint16(b[i:i+2]))))
	}
	return savedFramedOut(ctx, al.Inputs{"channels": int64(channels), "frames": int64(frames), "sample_rate": rate, "samples": samples})
}
func savedAIFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	a, ok := in["audio"].(al.Inputs)
	if len(in) != 1 || !ok || len(a) != 4 {
		return nil, bad
	}
	ch, cok := a["channels"].(int64)
	frames, fok := a["frames"].(int64)
	rate, rok := a["sample_rate"].(int64)
	samples, sok := a["samples"].([]any)
	if !cok || !fok || !rok || !sok || ch < 1 || ch > 8 || frames < 0 || rate < 1 || rate > 384000 {
		return nil, bad
	}
	if len(samples) > 16384 || frames > 16384 {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(samples)) != ch*frames {
		return nil, bad
	}
	b := []byte("FORM")
	b = binary.BigEndian.AppendUint32(b, uint32(46+2*len(samples)))
	b = append(b, "AIFFCOMM"...)
	b = binary.BigEndian.AppendUint32(b, 18)
	b = binary.BigEndian.AppendUint16(b, uint16(ch))
	b = binary.BigEndian.AppendUint32(b, uint32(frames))
	b = binary.BigEndian.AppendUint16(b, 16)
	b = append(b, savedAIFFRateBytes(uint64(rate))...)
	b = append(b, "SSND"...)
	b = binary.BigEndian.AppendUint32(b, uint32(8+2*len(samples)))
	b = binary.BigEndian.AppendUint64(b, 0)
	for _, raw := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < -32768 || v > 32767 {
			return nil, bad
		}
		b = binary.BigEndian.AppendUint16(b, uint16(int16(v)))
	}
	return savedFramedOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedNetstringsRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedFramedBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= 8192 {
			return nil, al.Reject(al.Limit)
		}
		i := bytes.IndexByte(b, ':')
		if i < 1 || i > 6 {
			return nil, bad
		}
		s := string(b[:i])
		if len(s) > 1 && s[0] == '0' {
			return nil, bad
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return nil, bad
			}
		}
		n, e := strconv.Atoi(s)
		if e != nil {
			return nil, bad
		}
		if n > savedFramedCap {
			return nil, al.Reject(al.Limit)
		}
		start := i + 1
		if n >= len(b)-start || b[start+n] != ',' {
			return nil, bad
		}
		out = append(out, base64.StdEncoding.EncodeToString(b[start:start+n]))
		b = b[start+n+1:]
	}
	return savedFramedOut(ctx, out)
}
func savedNetstringsWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	items, ok := in["items"].([]any)
	if len(in) != 1 || !ok {
		return nil, bad
	}
	if len(items) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	var out bytes.Buffer
	for _, v := range items {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, e := savedFramedBytes(v)
		if e != nil {
			return nil, e
		}
		out.WriteString(strconv.Itoa(len(b)))
		out.WriteByte(':')
		out.Write(b)
		out.WriteByte(',')
		if out.Len() > savedFramedCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedFramedOut(ctx, base64.StdEncoding.EncodeToString(out.Bytes()))
}
