package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
	"time"
)

const savedTransformBytes = 256 << 10
const savedTransformRows = 4096

func registerSavedTransformBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		out        al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"worksheet.decode_dbf_records", "data", al.Records, savedDBFRecords},
		{"audio.wav_pcm16_decode_samples", "data", al.Object, savedWAVSamples},
		{"file.decode_idx_integer_tensor", "data", al.Object, savedIDXTensor},
		{"encoding.quoted_printable_decode_bytes", "text", al.String, savedQuotedPrintable},
		{"encoding.uu_decode_bytes", "text", al.String, savedUUDecode},
		{"file.decode_midi_note_events", "data", al.Object, savedMIDINotes},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedTransformData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedTransformBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedTransformBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedTransformOutput(ctx context.Context, v any) (any, error) {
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
func savedDBFNumber(s string, scale int64) (any, error) {
	invalid := al.Reject(al.Invalid)
	s = strings.Trim(s, " ")
	if s == "" {
		return nil, nil
	}
	neg := strings.HasPrefix(s, "-")
	if neg || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || dot != (scale > 0) || int64(len(frac)) != scale {
		return nil, invalid
	}
	for _, c := range []byte(whole + frac) {
		if c < '0' || c > '9' {
			return nil, invalid
		}
	}
	digits := strings.TrimLeft(whole+frac, "0")
	if digits == "" {
		digits = "0"
	}
	if neg && digits != "0" {
		digits = "-" + digits
	}
	n, e := strconv.ParseInt(digits, 10, 64)
	if e != nil {
		return nil, invalid
	}
	if scale == 0 {
		return n, nil
	}
	return al.Inputs{"minor": n, "scale": scale}, nil
}
func savedDBFRecords(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedTransformData(ctx, in)
	if e != nil {
		return nil, e
	}
	// Reuse the reviewed schema profile rather than guessing widths/types.
	schema, e := savedDBFSchema(ctx, in)
	if e != nil {
		return nil, e
	}
	s := schema.(al.Inputs)
	count := s["record_count"].(int64)
	width := s["record_bytes"].(int64)
	header := s["header_bytes"].(int64)
	fields := s["fields"].([]any)
	if count > savedTransformRows || count*int64(len(fields)) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	out := make([]any, 0, int(count))
	for i := int64(0); i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := b[header+i*width : header+(i+1)*width]
		if r[0] != ' ' && r[0] != '*' {
			return nil, invalid
		}
		values := al.Inputs{}
		for _, raw := range fields {
			f := raw.(al.Inputs)
			name := f["name"].(string)
			off, n := f["offset"].(int64), f["width"].(int64)
			v := string(r[off : off+n])
			var value any
			for _, c := range []byte(v) {
				if c < 32 || c > 126 {
					return nil, invalid
				}
			}
			switch f["type"].(string) {
			case "C":
				value = strings.TrimRight(v, " ")
			case "N":
				value, e = savedDBFNumber(v, f["decimals"].(int64))
				if e != nil {
					return nil, e
				}
			case "L":
				switch v {
				case "T", "t", "Y", "y":
					value = true
				case "F", "f", "N", "n":
					value = false
				case "?", " ":
					value = nil
				default:
					return nil, invalid
				}
			case "D":
				if strings.Trim(v, " ") != "" {
					d, e := time.Parse("20060102", v)
					if e != nil || d.Year() == 0 || d.Format("20060102") != v {
						return nil, invalid
					}
					value = d.Format("2006-01-02")
				}
			default:
				return nil, invalid
			}
			values[name] = value
		}
		out = append(out, al.Inputs{"ordinal": i, "deleted": r[0] == '*', "values": values})
	}
	return savedTransformOutput(ctx, out)
}
func savedWAVSamples(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	w, e := parseWAVPCM16(s)
	if e != nil {
		return nil, e
	}
	if w.frames > savedTransformRows {
		return nil, al.Reject(al.Limit)
	}
	frames := make([]any, 0, int(w.frames))
	at := wavPCM16HeaderBytes
	for i := int64(0); i < w.frames; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		samples := make([]any, 0, int(w.channels))
		for c := int64(0); c < w.channels; c++ {
			samples = append(samples, int64(int16(binary.LittleEndian.Uint16(w.raw[at:at+2]))))
			at += 2
		}
		frames = append(frames, samples)
	}
	return savedTransformOutput(ctx, al.Inputs{"channels": w.channels, "rate_hz": w.rate, "frames": frames})
}
func savedIDXTensor(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedTransformData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 4 || b[0] != 0 || b[1] != 0 {
		return nil, invalid
	}
	rank := int(b[3])
	if rank < 1 {
		return nil, invalid
	}
	if rank > 4 {
		return nil, al.Reject(al.Limit)
	}
	offset := 4 + 4*rank
	if offset > len(b) {
		return nil, invalid
	}
	width := 0
	kind := ""
	switch b[2] {
	case 8:
		width = 1
		kind = "uint8"
	case 9:
		width = 1
		kind = "int8"
	case 11:
		width = 2
		kind = "int16"
	case 12:
		width = 4
		kind = "int32"
	default:
		return nil, invalid
	}
	count := int64(1)
	shape := make([]any, 0, rank)
	for i := 0; i < rank; i++ {
		n := int64(binary.BigEndian.Uint32(b[4+4*i:]))
		if n == 0 {
			return nil, invalid
		}
		if n > 65536/count {
			return nil, al.Reject(al.Limit)
		}
		count *= n
		shape = append(shape, n)
	}
	if count*int64(width) != int64(len(b)-offset) {
		return nil, invalid
	}
	values := make([]any, 0, int(count))
	for i := int64(0); i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var v int64
		switch b[2] {
		case 8:
			v = int64(b[offset])
		case 9:
			v = int64(int8(b[offset]))
		case 11:
			v = int64(int16(binary.BigEndian.Uint16(b[offset:])))
		case 12:
			v = int64(int32(binary.BigEndian.Uint32(b[offset:])))
		}
		values = append(values, v)
		offset += width
	}
	return savedTransformOutput(ctx, al.Inputs{"kind": kind, "shape": shape, "values": values})
}
func savedQuotedPrintable(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedTransformBytes {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	out := make([]byte, 0, len(s))
	line := 0
	hexval := func(c byte) (byte, bool) {
		if c >= '0' && c <= '9' {
			return c - '0', true
		}
		if c >= 'A' && c <= 'F' {
			return c - 'A' + 10, true
		}
		return 0, false
	}
	for i := 0; i < len(s); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := s[i]
		if c == '\r' {
			if i+1 >= len(s) || s[i+1] != '\n' {
				return nil, invalid
			}
			out = append(out, '\r', '\n')
			line = 0
			i += 2
			continue
		}
		if c == '=' {
			if i+2 >= len(s) {
				return nil, invalid
			}
			if s[i+1:i+3] == "\r\n" {
				if line+1 > 76 || i+3 == len(s) {
					return nil, invalid
				}
				line = 0
				i += 3
				continue
			}
			a, ok := hexval(s[i+1])
			b, bok := hexval(s[i+2])
			if !ok || !bok {
				return nil, invalid
			}
			out = append(out, a<<4|b)
			line += 3
			i += 3
		} else {
			if c != '\t' && (c < 32 || c > 126) {
				return nil, invalid
			}
			if (c == ' ' || c == '\t') && (i+1 == len(s) || s[i+1] == '\r') {
				return nil, invalid
			}
			out = append(out, c)
			line++
			i++
		}
		if line > 76 {
			return nil, invalid
		}
	}
	return savedTransformOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedUUDecode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedTransformBytes {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return nil, invalid
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 3 || lines[len(lines)-1] != "end" {
		return nil, invalid
	}
	h := strings.SplitN(lines[0], " ", 3)
	if len(h) != 3 || h[0] != "begin" || len(h[1]) != 3 || h[2] == "" {
		return nil, invalid
	}
	for _, c := range []byte(h[1]) {
		if c < '0' || c > '7' {
			return nil, invalid
		}
	}
	for _, c := range []byte(h[2]) {
		if c < 32 || c > 126 {
			return nil, invalid
		}
	}
	val := func(c byte) (byte, bool) {
		if c < 32 || c > 96 {
			return 0, false
		}
		return (c - 32) & 63, true
	}
	out := make([]byte, 0)
	zero := false
	for i, l := range lines[1 : len(lines)-1] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" || zero {
			return nil, invalid
		}
		n, ok := val(l[0])
		if !ok || n > 45 {
			return nil, invalid
		}
		if n == 0 {
			if len(l) != 1 || i != len(lines)-3 {
				return nil, invalid
			}
			zero = true
			continue
		}
		if len(l) != 1+4*((int(n)+2)/3) {
			return nil, invalid
		}
		payload := make([]byte, 0, int(n)+2)
		for k := 1; k < len(l); k += 4 {
			a, ak := val(l[k])
			b, bk := val(l[k+1])
			c, ck := val(l[k+2])
			d, dk := val(l[k+3])
			if !ak || !bk || !ck || !dk {
				return nil, invalid
			}
			payload = append(payload, a<<2|b>>4, b<<4|c>>2, c<<6|d)
		}
		for _, v := range payload[n:] {
			if v != 0 {
				return nil, invalid
			}
		}
		out = append(out, payload[:n]...)
		if len(out) > savedTransformBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	if !zero {
		return nil, invalid
	}
	return savedTransformOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedMIDINotes(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedTransformData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	be := binary.BigEndian
	if len(b) < 14 || string(b[:4]) != "MThd" || be.Uint32(b[4:8]) != 6 {
		return nil, invalid
	}
	format, n, division := be.Uint16(b[8:10]), be.Uint16(b[10:12]), be.Uint16(b[12:14])
	if format > 2 || n == 0 || format == 0 && n != 1 {
		return nil, invalid
	}
	if n > 128 {
		return nil, al.Reject(al.Limit)
	}
	var timing al.Inputs
	if division&0x8000 == 0 {
		if division == 0 {
			return nil, invalid
		}
		timing = al.Inputs{"kind": "ppqn", "ticks_per_quarter": int64(division)}
	} else {
		f, t := int8(division>>8), uint8(division)
		if f != -24 && f != -25 && f != -29 && f != -30 || t == 0 {
			return nil, invalid
		}
		timing = al.Inputs{"kind": "smpte", "frame_code": int64(f), "ticks_per_frame": int64(t)}
	}
	out := make([]any, 0)
	at := 14
	total := 0
	for track := 0; track < int(n); track++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(b)-at < 8 || string(b[at:at+4]) != "MTrk" {
			return nil, invalid
		}
		size := int64(be.Uint32(b[at+4 : at+8]))
		at += 8
		if size > int64(len(b)-at) {
			return nil, invalid
		}
		end := at + int(size)
		vlq := func() (int64, bool) {
			var v int64
			for i := 0; i < 4; i++ {
				if at >= end {
					return 0, false
				}
				c := b[at]
				at++
				if i == 0 && c == 0x80 {
					return 0, false
				}
				v = v<<7 | int64(c&127)
				if c&128 == 0 {
					return v, true
				}
			}
			return 0, false
		}
		var tick int64
		var running byte
		ended := false
		ordinal := int64(0)
		for at < end {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if total >= 32768 {
				return nil, al.Reject(al.Limit)
			}
			total++
			delta, ok := vlq()
			if !ok || at >= end {
				return nil, invalid
			}
			tick += delta
			status := b[at]
			if status&128 != 0 {
				at++
				if status >= 0x80 && status <= 0xef {
					running = status
				} else {
					running = 0
				}
			} else {
				status = running
				if status == 0 {
					return nil, invalid
				}
			}
			if status == 0xff {
				if at >= end {
					return nil, invalid
				}
				kind := b[at]
				at++
				if kind >= 128 {
					return nil, invalid
				}
				l, ok := vlq()
				if !ok || l > int64(end-at) {
					return nil, invalid
				}
				at += int(l)
				if kind == 0x2f {
					if l != 0 || at != end {
						return nil, invalid
					}
					ended = true
					break
				}
			} else if status == 0xf0 || status == 0xf7 {
				l, ok := vlq()
				if !ok || l > int64(end-at) {
					return nil, invalid
				}
				at += int(l)
			} else if status >= 0x80 && status <= 0xef {
				k := status >> 4
				count := 2
				if k == 0xc || k == 0xd {
					count = 1
				}
				if end-at < count {
					return nil, invalid
				}
				for _, v := range b[at : at+count] {
					if v >= 128 {
						return nil, invalid
					}
				}
				if k == 8 || k == 9 {
					if len(out) >= savedTransformRows {
						return nil, al.Reject(al.Limit)
					}
					kind := "note_off"
					if k == 9 && b[at+1] != 0 {
						kind = "note_on"
					}
					out = append(out, al.Inputs{"track": int64(track), "event_ordinal": ordinal, "tick": tick, "channel": int64(status & 15), "key": int64(b[at]), "velocity": int64(b[at+1]), "kind": kind})
				}
				at += count
			} else {
				return nil, invalid
			}
			ordinal++
		}
		if !ended {
			return nil, invalid
		}
	}
	if at != len(b) {
		return nil, invalid
	}
	return savedTransformOutput(ctx, al.Inputs{"format": int64(format), "timing": timing, "events": out})
}
