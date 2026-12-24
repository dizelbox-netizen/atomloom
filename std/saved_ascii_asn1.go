package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedASCIIASN1(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.z85_encode_bytes", al.Ports{"data": al.String}, al.String, savedZ85Encode},
		{"encoding.z85_decode_bytes", al.Ports{"text": al.String}, al.String, savedZ85Decode},
		{"image.decode_netpbm_ascii_samples", al.Ports{"data": al.String}, al.Object, savedASCIIImageRead},
		{"image.encode_netpbm_ascii_samples", al.Ports{"image": al.Object}, al.String, savedASCIIImageWrite},
		{"file.decode_asn1_definite_tlv_records", al.Ports{"data": al.String}, al.Records, savedASN1Read},
		{"file.encode_asn1_definite_tlv_records", al.Ports{"records": al.Records}, al.String, savedASN1Write},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}

const savedZ85Alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-:+=^!/*?&<>()[]{}@%$#"

func savedZ85Encode(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b)%4 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]byte, len(b)/4*5)
	for i, j := 0, 0; i < len(b); i, j = i+4, j+5 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := binary.BigEndian.Uint32(b[i : i+4])
		for k := 4; k >= 0; k-- {
			out[j+k] = savedZ85Alphabet[n%85]
			n /= 85
		}
	}
	return savedLegacyWriterOut(ctx, string(out))
}
func savedZ85Decode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || len(s)%5 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedLegacyWriterCap/4*5 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, len(s)/5*4)
	for i, j := 0, 0; i < len(s); i, j = i+5, j+4 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var n uint64
		for k := 0; k < 5; k++ {
			v := strings.IndexByte(savedZ85Alphabet, s[i+k])
			if v < 0 {
				return nil, al.Reject(al.Invalid)
			}
			n = n*85 + uint64(v)
		}
		if n > 0xffffffff {
			return nil, al.Reject(al.Invalid)
		}
		binary.BigEndian.PutUint32(out[j:j+4], uint32(n))
	}
	return savedLegacyWriterEncoded(ctx, out)
}
func savedASCIIImageRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	if len(b) < 2 || b[0] != 'P' {
		return nil, bad
	}
	for _, v := range b {
		if v > 126 || v < 32 && v != '\t' && v != '\n' && v != '\r' && v != '\v' && v != '\f' {
			return nil, bad
		}
	}
	at := 0
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f' }
	token := func() string {
		for at < len(b) {
			if space(b[at]) {
				at++
				continue
			}
			if b[at] == '#' {
				for at < len(b) && b[at] != '\n' && b[at] != '\r' {
					at++
				}
				continue
			}
			break
		}
		start := at
		for at < len(b) && !space(b[at]) && b[at] != '#' {
			at++
		}
		return string(b[start:at])
	}
	magic := token()
	var ch int64 = 1
	if magic == "P3" {
		ch = 3
	} else if magic != "P2" {
		return nil, bad
	}
	number := func() (int64, bool) {
		s := token()
		if s == "" {
			return 0, false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return 0, false
			}
		}
		n, e := strconv.ParseInt(s, 10, 64)
		return n, e == nil
	}
	w, wok := number()
	h, hok := number()
	max, mok := number()
	if !wok || !hok || !mok || w < 1 || h < 1 || max < 1 || max > 65535 {
		return nil, bad
	}
	if w > 32768/h || w*h > 32768/ch {
		return nil, al.Reject(al.Limit)
	}
	samples := make([]any, 0, w*h*ch)
	for i := int64(0); i < w*h*ch; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := number()
		if !ok || v > max {
			return nil, bad
		}
		samples = append(samples, v)
	}
	if token() != "" {
		return nil, bad
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"width": w, "height": h, "channels": ch, "max_sample": max, "samples": samples})
}
func savedASCIIImageWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 5 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	ch, cok := m["channels"].(int64)
	max, mok := m["max_sample"].(int64)
	values, vok := m["samples"].([]any)
	if !wok || !hok || !cok || !mok || !vok || w < 1 || h < 1 || ch != 1 && ch != 3 || max < 1 || max > 65535 {
		return nil, bad
	}
	if w > 32768/h || w*h > 32768/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(values)) != w*h*ch {
		return nil, bad
	}
	var b strings.Builder
	magic := "P2"
	if ch == 3 {
		magic = "P3"
	}
	fmt.Fprintf(&b, "%s\n%d %d\n%d\n", magic, w, h, max)
	for i, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < 0 || v > max {
			return nil, bad
		}
		b.WriteString(strconv.FormatInt(v, 10))
		if int64(i+1)%ch == 0 {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	return savedLegacyWriterEncoded(ctx, []byte(b.String()))
}
func savedASN1Read(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		id := b[0]
		b = b[1:]
		cls, tag := int64(id>>6), int64(id&31)
		if tag == 31 {
			tag = 0
			first := true
			for {
				if len(b) == 0 {
					return nil, bad
				}
				v := b[0]
				b = b[1:]
				if first && v&127 == 0 {
					return nil, bad
				}
				first = false
				if tag > 0x7fffffff>>7 {
					return nil, bad
				}
				tag = tag<<7 | int64(v&127)
				if tag > 0x7fffffff {
					return nil, bad
				}
				if v&128 == 0 {
					break
				}
			}
			if tag < 31 {
				return nil, bad
			}
		}
		if cls == 0 && tag == 0 || len(b) == 0 {
			return nil, bad
		}
		n := int(b[0])
		b = b[1:]
		if n >= 128 {
			count := n & 127
			if count < 1 || count > 3 || len(b) < count || b[0] == 0 {
				return nil, bad
			}
			n = 0
			for _, v := range b[:count] {
				n = n<<8 | int(v)
			}
			b = b[count:]
			if n < 128 {
				return nil, bad
			}
		}
		if n > len(b) {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"class": cls, "constructed": id&32 != 0, "tag": tag, "data_base64": base64.StdEncoding.EncodeToString(b[:n])})
		b = b[n:]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedASN1Write(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, bad
		}
		cls, cok := m["class"].(int64)
		tag, tok := m["tag"].(int64)
		constructed, bok := m["constructed"].(bool)
		if !cok || !tok || !bok || cls < 0 || cls > 3 || tag < 0 || tag > 0x7fffffff || cls == 0 && tag == 0 {
			return nil, bad
		}
		payload, e := savedLegacyWriterBytes(m["data_base64"])
		if e != nil {
			return nil, e
		}
		id := byte(cls << 6)
		if constructed {
			id |= 32
		}
		if tag < 31 {
			out = append(out, id|byte(tag))
		} else {
			out = append(out, id|31)
			var tmp [5]byte
			i := 5
			for {
				i--
				tmp[i] = byte(tag & 127)
				tag >>= 7
				if tag == 0 {
					break
				}
			}
			for j := i; j < 4; j++ {
				tmp[j] |= 128
			}
			out = append(out, tmp[i:]...)
		}
		n := len(payload)
		if n < 128 {
			out = append(out, byte(n))
		} else {
			var tmp [3]byte
			i := 3
			for x := n; x > 0; x >>= 8 {
				i--
				tmp[i] = byte(x)
			}
			out = append(out, 128|byte(3-i))
			out = append(out, tmp[i:]...)
		}
		if len(out)+len(payload) > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, payload...)
	}
	return savedLegacyWriterEncoded(ctx, out)
}
