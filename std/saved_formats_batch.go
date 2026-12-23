package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

const savedFormatsCap = 256 << 10

func registerSavedFormatsBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		out        al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_intel_hex_segments", "text", al.Object, savedIntelHex},
		{"file.decode_motorola_srec_segments", "text", al.Object, savedSrec},
		{"file.decode_nmea_sentences", "text", al.Records, savedNMEA},
		{"image.decode_pbm_bitmap", "data", al.Object, savedPBM},
		{"image.decode_pfm_samples", "data", al.Object, savedPFM},
		{"file.decode_au_pcm16_samples", "data", al.Object, savedAU},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedFormatsBytes(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedFormatsCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedFormatsCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedFormatsLines(ctx context.Context, in al.Inputs) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedFormatsCap {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return nil, al.Reject(al.Invalid)
	}
	for _, c := range []byte(s) {
		if c != '\n' && (c < 32 || c > 126) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if s == "" {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), nil
}
func savedFormatsOutput(ctx context.Context, v any) (any, error) {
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

type savedAddressBytes map[uint64]byte

func (m savedAddressBytes) add(addr uint64, b []byte, limit uint64) error {
	if addr > limit || uint64(len(b)) > limit+1-addr {
		return al.Reject(al.Invalid)
	}
	if len(b) > 65536-len(m) {
		return al.Reject(al.Limit)
	}
	for i, c := range b {
		a := addr + uint64(i)
		if _, ok := m[a]; ok {
			return al.Reject(al.Conflict)
		}
		m[a] = c
	}
	return nil
}
func (m savedAddressBytes) segments(ctx context.Context) ([]any, error) {
	keys := make([]uint64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]any, 0)
	for i := 0; i < len(keys); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		start := keys[i]
		j := i + 1
		for j < len(keys) && keys[j] == keys[j-1]+1 {
			j++
		}
		data := make([]byte, j-i)
		for k := i; k < j; k++ {
			data[k-i] = m[keys[k]]
		}
		out = append(out, al.Inputs{"address": int64(start), "bytes": int64(len(data)), "data_base64": base64.StdEncoding.EncodeToString(data)})
		i = j
	}
	return out, nil
}
func savedIntelHex(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedFormatsLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(lines) == 0 {
		return nil, invalid
	}
	if len(lines) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	m := savedAddressBytes{}
	var base uint64
	var entry any
	done := false
	for i, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(line) < 11 || line[0] != ':' || len(line) > 521 {
			return nil, invalid
		}
		r, e := hex.DecodeString(line[1:])
		if e != nil || len(r) < 5 || len(r) != int(r[0])+5 {
			return nil, invalid
		}
		var sum byte
		for _, c := range r {
			sum += c
		}
		if sum != 0 {
			return nil, invalid
		}
		addr := uint64(binary.BigEndian.Uint16(r[1:3]))
		kind := r[3]
		data := r[4 : len(r)-1]
		switch kind {
		case 0:
			if addr+uint64(len(data)) > 65536 {
				return nil, invalid
			}
			if e := m.add(base+addr, data, math.MaxUint32); e != nil {
				return nil, e
			}
		case 1:
			if addr != 0 || len(data) != 0 || i != len(lines)-1 {
				return nil, invalid
			}
			done = true
		case 2:
			if addr != 0 || len(data) != 2 {
				return nil, invalid
			}
			base = uint64(binary.BigEndian.Uint16(data)) << 4
		case 4:
			if addr != 0 || len(data) != 2 {
				return nil, invalid
			}
			base = uint64(binary.BigEndian.Uint16(data)) << 16
		case 3, 5:
			if addr != 0 || len(data) != 4 || entry != nil {
				return nil, invalid
			}
			v := uint64(binary.BigEndian.Uint32(data))
			typeName := "linear"
			if kind == 3 {
				v = uint64(binary.BigEndian.Uint16(data[:2])) << 4
				v += uint64(binary.BigEndian.Uint16(data[2:]))
				typeName = "segment"
			}
			entry = al.Inputs{"kind": typeName, "address": int64(v)}
		default:
			return nil, invalid
		}
	}
	if !done {
		return nil, invalid
	}
	out, e := m.segments(ctx)
	if e != nil {
		return nil, e
	}
	return savedFormatsOutput(ctx, al.Inputs{"segments": out, "entry": entry})
}
func savedSrec(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedFormatsLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(lines) == 0 {
		return nil, invalid
	}
	if len(lines) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	m := savedAddressBytes{}
	width, count := 0, 0
	countSeen, done := false, false
	var entry int64
	for i, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(line) < 10 || line[0] != 'S' || len(line) > 514 {
			return nil, invalid
		}
		kind := line[1]
		size := 0
		switch kind {
		case '0', '1', '5', '9':
			size = 2
		case '2', '6', '8':
			size = 3
		case '3', '7':
			size = 4
		default:
			return nil, invalid
		}
		b, e := hex.DecodeString(line[2:])
		if e != nil || len(b) < size+2 || int(b[0]) != len(b)-1 {
			return nil, invalid
		}
		var sum byte
		for _, v := range b {
			sum += v
		}
		if sum != 255 {
			return nil, invalid
		}
		addr := uint64(0)
		for _, c := range b[1 : 1+size] {
			addr = addr<<8 | uint64(c)
		}
		data := b[1+size : len(b)-1]
		switch kind {
		case '0':
			if i != 0 || addr != 0 {
				return nil, invalid
			}
		case '1', '2', '3':
			if countSeen || len(data) == 0 || width != 0 && width != size {
				return nil, invalid
			}
			width = size
			count++
			if e := m.add(addr, data, (uint64(1)<<uint(8*size))-1); e != nil {
				return nil, e
			}
		case '5', '6':
			if countSeen || count == 0 || len(data) != 0 || addr != uint64(count) {
				return nil, invalid
			}
			countSeen = true
		case '7', '8', '9':
			if width != size || len(data) != 0 || i != len(lines)-1 {
				return nil, invalid
			}
			entry = int64(addr)
			done = true
		}
	}
	if !done || count == 0 {
		return nil, invalid
	}
	out, e := m.segments(ctx)
	if e != nil {
		return nil, e
	}
	return savedFormatsOutput(ctx, al.Inputs{"segments": out, "entry_address": entry})
}
func savedNMEA(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedFormatsLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(lines) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(lines))
	for _, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(line) < 9 || len(line) > 80 || line[0] != '$' || line[len(line)-3] != '*' {
			return nil, invalid
		}
		body := line[1 : len(line)-3]
		h := line[len(line)-2:]
		if strings.ToUpper(h) != h {
			return nil, invalid
		}
		crc, e := hex.DecodeString(h)
		if e != nil {
			return nil, invalid
		}
		var sum byte
		for _, c := range []byte(body) {
			if c == '*' || c == '$' || c == '!' {
				return nil, invalid
			}
			sum ^= c
		}
		if sum != crc[0] {
			return nil, invalid
		}
		fields := strings.Split(body, ",")
		id := fields[0]
		if len(id) != 5 {
			return nil, invalid
		}
		for _, c := range []byte(id) {
			if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return nil, invalid
			}
		}
		values := make([]any, 0, len(fields)-1)
		for _, s := range fields[1:] {
			values = append(values, s)
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out)), "talker": id[:2], "sentence": id[2:], "fields": values})
	}
	return savedFormatsOutput(ctx, out)
}
func savedPBM(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatsBytes(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	at := 0
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' }
	token := func() (string, bool) {
		for at < len(b) {
			if space(b[at]) {
				at++
				continue
			}
			if b[at] == '#' {
				for at < len(b) && b[at] != '\n' {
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
		return string(b[start:at]), at > start
	}
	if len(b) < 2 || b[0] != 'P' {
		return nil, invalid
	}
	magic, ok := token()
	if !ok || magic != "P4" {
		return nil, invalid
	}
	var dims [2]int64
	for i := 0; i < 2; i++ {
		s, ok := token()
		if !ok {
			return nil, invalid
		}
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 1 || strconv.FormatInt(n, 10) != s {
			return nil, invalid
		}
		dims[i] = n
	}
	w, h := dims[0], dims[1]
	if w > 65536/h {
		return nil, al.Reject(al.Limit)
	}
	if at >= len(b) || !space(b[at]) {
		return nil, invalid
	}
	if b[at] == '\r' && at+1 < len(b) && b[at+1] == '\n' {
		at += 2
	} else {
		at++
	}
	stride := (w + 7) / 8
	if stride*h != int64(len(b)-at) {
		return nil, invalid
	}
	out := make([]any, 0, int(w*h))
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := int64(0); x < w; x++ {
			out = append(out, int64((b[int64(at)+y*stride+x/8]>>uint(7-x%8))&1))
		}
	}
	return savedFormatsOutput(ctx, al.Inputs{"width": w, "height": h, "bits": out})
}
func savedPFM(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatsBytes(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	at := 0
	line := func() (string, bool) {
		n := bytes.IndexByte(b[at:], '\n')
		if n < 0 || n > 256 {
			return "", false
		}
		s := strings.TrimSuffix(string(b[at:at+n]), "\r")
		at += n + 1
		return s, true
	}
	magic, ok := line()
	channels := int64(0)
	if !ok {
		return nil, invalid
	}
	switch magic {
	case "PF":
		channels = 3
	case "Pf":
		channels = 1
	default:
		return nil, invalid
	}
	dims, ok := line()
	if !ok {
		return nil, invalid
	}
	p := strings.Fields(dims)
	if len(p) != 2 {
		return nil, invalid
	}
	w, we := strconv.ParseInt(p[0], 10, 64)
	h, he := strconv.ParseInt(p[1], 10, 64)
	if we != nil || he != nil || w < 1 || h < 1 || strconv.FormatInt(w, 10) != p[0] || strconv.FormatInt(h, 10) != p[1] {
		return nil, invalid
	}
	if w > 4096/h || w*h > 4096/channels {
		return nil, al.Reject(al.Limit)
	}
	scaleText, ok := line()
	if !ok {
		return nil, invalid
	}
	sr, e := savedDecimalCoordinate(scaleText)
	if e != nil {
		return nil, e
	}
	s := sr.(al.Inputs)
	scale, ok := new(big.Rat).SetString(s["numerator"].(string) + "/" + s["denominator"].(string))
	if !ok || scale.Sign() == 0 {
		return nil, invalid
	}
	var order binary.ByteOrder = binary.BigEndian
	endian := "big"
	if scale.Sign() < 0 {
		order = binary.LittleEndian
		endian = "little"
		scale.Neg(scale)
	}
	if w*h*channels*4 != int64(len(b)-at) {
		return nil, invalid
	}
	out := make([]any, 0, int(w*h*channels))
	for y := int64(0); y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := int64(at) + (h-1-y)*w*channels*4
		for x := int64(0); x < w*channels; x++ {
			bits := order.Uint32(b[row+x*4:])
			v := new(big.Rat).SetFloat64(float64(math.Float32frombits(bits)))
			if v == nil {
				return nil, invalid
			}
			v.Mul(v, scale)
			var wire [4]byte
			binary.BigEndian.PutUint32(wire[:], bits)
			out = append(out, al.Inputs{"bits_hex": hex.EncodeToString(wire[:]), "numerator": v.Num().String(), "denominator": v.Denom().String()})
		}
	}
	return savedFormatsOutput(ctx, al.Inputs{"width": w, "height": h, "channels": channels, "endian": endian, "scale": al.Inputs{"numerator": scale.Num().String(), "denominator": scale.Denom().String()}, "samples": out})
}
func savedAU(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatsBytes(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 24 || string(b[:4]) != ".snd" {
		return nil, invalid
	}
	be := binary.BigEndian
	off, size, enc, rate, channels := int64(be.Uint32(b[4:8])), int64(be.Uint32(b[8:12])), be.Uint32(b[12:16]), int64(be.Uint32(b[16:20])), int64(be.Uint32(b[20:24]))
	if off < 24 || off > int64(len(b)) || size != int64(len(b))-off || enc != 3 || rate < 1 || rate > 384000 || channels < 1 || channels > 8 || size%(channels*2) != 0 {
		return nil, invalid
	}
	frames := size / (channels * 2)
	if frames > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, int(frames))
	for i := int64(0); i < frames; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := make([]any, 0, int(channels))
		for ch := int64(0); ch < channels; ch++ {
			row = append(row, int64(int16(be.Uint16(b[off:off+2]))))
			off += 2
		}
		out = append(out, row)
	}
	return savedFormatsOutput(ctx, al.Inputs{"rate_hz": rate, "channels": channels, "frames": out})
}
