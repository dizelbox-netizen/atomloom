package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedByteCap = 128 << 10
const savedByteRows = 512

func registerSavedByteTools(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"binary.diff_changed_byte_ranges", al.Ports{"before": al.String, "after": al.String}, al.Object, diffSavedBytes},
		{"binary.decode_fixed_integer_words", al.Ports{"data": al.String, "width": al.Int, "signed": al.Bool, "endian": al.String}, al.Records, decodeFixedIntegerWords},
		{"binary.find_zero_byte_runs", al.Ports{"data": al.String, "minimum": al.Int}, al.Records, findZeroByteRuns},
		{"binary.audit_crc32_frames", al.Ports{"data": al.String, "frames": al.Records, "endian": al.String}, al.Object, auditCRC32Frames},
		{"text.audit_saved_conflict_markers", al.Ports{"text": al.String}, al.Object, auditConflictMarkers},
		{"binary.inspect_unicode_bom", al.Ports{"data": al.String}, al.Object, inspectUnicodeBOM},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				got, e := op.fn(ctx, in)
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				return got, e
			}}); e != nil {
			return e
		}
	}
	return nil
}
func savedByteDecode(s string) ([]byte, error) {
	if len(s) > base64.StdEncoding.EncodedLen(savedByteCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedByteCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedByteRanges(ctx context.Context, total, minWidth int, match func(int) bool) ([]any, error) {
	rows := []any{}
	start := -1
	for i := 0; i <= total; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if i < total && match(i) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= minWidth {
			if len(rows) == savedByteRows {
				return nil, al.Reject(al.Limit)
			}
			rows = append(rows, al.Inputs{"start": int64(start), "end": int64(i)})
		}
		start = -1
	}
	return rows, nil
}
func diffSavedBytes(ctx context.Context, in al.Inputs) (any, error) {
	a, e := savedByteDecode(in["before"].(string))
	if e != nil {
		return nil, e
	}
	b, e := savedByteDecode(in["after"].(string))
	if e != nil {
		return nil, e
	}
	ranges, e := savedByteRanges(ctx, max(len(a), len(b)), 1, func(i int) bool { return i >= len(a) || i >= len(b) || a[i] != b[i] })
	if e != nil {
		return nil, e
	}
	return al.Inputs{"before_bytes": int64(len(a)), "after_bytes": int64(len(b)), "ranges": ranges}, nil
}
func findZeroByteRuns(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	n := in["minimum"].(int64)
	if n < 1 || n > savedByteCap {
		return bad()
	}
	return savedByteRanges(ctx, len(b), int(n), func(i int) bool { return b[i] == 0 })
}
func savedByteEndian(s string) (binary.ByteOrder, bool) {
	switch s {
	case "little":
		return binary.LittleEndian, true
	case "big":
		return binary.BigEndian, true
	}
	return nil, false
}
func decodeFixedIntegerWords(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	w := in["width"].(int64)
	signed := in["signed"].(bool)
	order, ok := savedByteEndian(in["endian"].(string))
	if !ok || (w != 1 && w != 2 && w != 4 && w != 8) || int64(len(b))%w != 0 {
		return bad()
	}
	if int64(len(b))/w > savedByteRows {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for i := 0; i < len(b); i += int(w) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var v uint64
		switch w {
		case 1:
			v = uint64(b[i])
		case 2:
			v = uint64(order.Uint16(b[i : i+2]))
		case 4:
			v = uint64(order.Uint32(b[i : i+4]))
		case 8:
			v = order.Uint64(b[i : i+8])
		}
		n := strconv.FormatUint(v, 10)
		if signed {
			if w < 8 && v&(uint64(1)<<(w*8-1)) != 0 {
				v |= ^uint64(0) << (w * 8)
			}
			n = strconv.FormatInt(int64(v), 10)
		}
		out = append(out, al.Inputs{"offset": int64(i), "value_decimal": n})
	}
	return out, nil
}

func auditCRC32Frames(ctx context.Context, in al.Inputs) (any, error) {
	data, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	frames := in["frames"].([]any)
	order, ok := savedByteEndian(in["endian"].(string))
	if !ok {
		return bad()
	}
	if len(frames) > savedByteRows {
		return nil, al.Reject(al.Limit)
	}
	mismatch := []any{}
	var end int64
	for i, raw := range frames {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		start, a := row["start"].(int64)
		size, b := row["payload_bytes"].(int64)
		if len(row) != 2 || !a || !b || start < end || size < 0 || start > int64(len(data))-4 || size > int64(len(data))-4-start {
			return bad()
		}
		at := start + size
		end = at + 4
		if crc32.ChecksumIEEE(data[start:at]) != order.Uint32(data[at:end]) {
			mismatch = append(mismatch, int64(i))
		}
	}
	return al.Inputs{"frame_count": int64(len(frames)), "mismatch_ordinals": mismatch}, nil
}
func auditConflictMarkers(ctx context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > savedByteCap {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return bad()
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	phase := 0
	start, base, split := int64(-1), int64(-1), int64(-1)
	for i, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line = strings.TrimSuffix(line, "\r")
		marker := func(prefix string) bool { return line == prefix || strings.HasPrefix(line, prefix+" ") }
		switch {
		case marker("<<<<<<<"):
			if phase != 0 {
				return bad()
			}
			phase = 1
			start = int64(i)
			base = -1
			split = -1
		case marker("|||||||"):
			if phase != 1 {
				return bad()
			}
			phase = 2
			base = int64(i)
		case line == "=======":
			if phase != 1 && phase != 2 {
				return bad()
			}
			phase = 3
			split = int64(i)
		case marker(">>>>>>>"):
			if phase != 3 {
				return bad()
			}
			if len(out) == savedByteRows {
				return nil, al.Reject(al.Limit)
			}
			var value any
			if base >= 0 {
				value = base
			}
			out = append(out, al.Inputs{"start": start, "base": value, "separator": split, "end": int64(i)})
			phase = 0
		}
	}
	if phase != 0 {
		return bad()
	}
	return al.Inputs{"regions": out}, nil
}
func inspectUnicodeBOM(_ context.Context, in al.Inputs) (any, error) {
	b, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	for _, m := range []struct {
		name   string
		prefix []byte
	}{
		{"UTF-32BE", []byte{0, 0, 0xfe, 0xff}}, {"UTF-32LE", []byte{0xff, 0xfe, 0, 0}},
		{"UTF-8", []byte{0xef, 0xbb, 0xbf}}, {"UTF-16BE", []byte{0xfe, 0xff}}, {"UTF-16LE", []byte{0xff, 0xfe}},
	} {
		if bytes.HasPrefix(b, m.prefix) {
			return al.Inputs{"bom": m.name, "payload_start": int64(len(m.prefix))}, nil
		}
	}
	return al.Inputs{"bom": nil, "payload_start": int64(0)}, nil
}
