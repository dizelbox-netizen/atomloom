package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"strconv"
)

func registerSavedByteTransforms(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"binary.apply_saved_byte_splices", al.Ports{"data": al.String, "edits": al.Records}, al.String, applySavedByteSplices},
		{"binary.slice_saved_byte_ranges", al.Ports{"data": al.String, "ranges": al.Records}, al.Records, sliceSavedByteRanges},
		{"binary.encode_fixed_integer_words", al.Ports{"values": al.Array, "width": al.Int, "signed": al.Bool, "endian": al.String}, al.String, encodeFixedIntegerWords},
		{"binary.encode_uvarint_stream", al.Ports{"values": al.Array}, al.String, encodeUvarintStream},
		{"binary.pack_set_bit_ordinals", al.Ports{"byte_count": al.Int, "positions": al.Array}, al.String, packSetBitOrdinals},
		{"binary.unpack_set_bit_ordinals", al.Ports{"data": al.String}, al.Array, unpackSetBitOrdinals},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return out, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func byteTransformRange(raw any, size, fields int) (al.Inputs, int, int, bool) {
	row, ok := raw.(al.Inputs)
	if !ok || len(row) != fields {
		return nil, 0, 0, false
	}
	start, sok := row["start"].(int64)
	end, eok := row["end"].(int64)
	if !sok || !eok || start < 0 || end < start || end > int64(size) {
		return nil, 0, 0, false
	}
	return row, int(start), int(end), true
}
func applySavedByteSplices(ctx context.Context, in al.Inputs) (any, error) {
	data, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	rows := in["edits"].([]any)
	if len(rows) > savedByteRows {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
	cursor, last := 0, -1
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, start, end, ok := byteTransformRange(raw, len(data), 3)
		if !ok || start < cursor || start <= last {
			return bad()
		}
		s, ok := row["data"].(string)
		if !ok {
			return bad()
		}
		payload, e := savedByteDecode(s)
		if e != nil {
			return nil, e
		}
		if len(out)+start-cursor+len(payload) > savedByteCap {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, data[cursor:start]...)
		out = append(out, payload...)
		cursor, last = end, start
	}
	if len(out)+len(data)-cursor > savedByteCap {
		return nil, al.Reject(al.Limit)
	}
	return base64.StdEncoding.EncodeToString(append(out, data[cursor:]...)), nil
}
func sliceSavedByteRanges(ctx context.Context, in al.Inputs) (any, error) {
	data, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	ranges := in["ranges"].([]any)
	if len(ranges) > savedByteRows {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	count := 0
	for _, raw := range ranges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		_, s, t, ok := byteTransformRange(raw, len(data), 2)
		if !ok {
			return bad()
		}
		count += t - s
		if count > savedByteCap {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"start": int64(s), "end": int64(t), "data": base64.StdEncoding.EncodeToString(data[s:t])})
	}
	return out, nil
}
func encodeFixedIntegerWords(ctx context.Context, in al.Inputs) (any, error) {
	width := in["width"].(int64)
	signed := in["signed"].(bool)
	order, ok := savedByteEndian(in["endian"].(string))
	if !ok || width != 1 && width != 2 && width != 4 && width != 8 {
		return bad()
	}
	values := in["values"].([]any)
	if len(values) > savedByteRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, int(width)*len(values))
	for i, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := raw.(string)
		if !ok || len(s) > 20 {
			return bad()
		}
		var n uint64
		if signed {
			x, e := strconv.ParseInt(s, 10, int(width*8))
			if e != nil || strconv.FormatInt(x, 10) != s {
				return bad()
			}
			n = uint64(x)
		} else {
			x, e := strconv.ParseUint(s, 10, int(width*8))
			if e != nil || strconv.FormatUint(x, 10) != s {
				return bad()
			}
			n = x
		}
		at := i * int(width)
		switch width {
		case 1:
			out[at] = byte(n)
		case 2:
			order.PutUint16(out[at:], uint16(n))
		case 4:
			order.PutUint32(out[at:], uint32(n))
		case 8:
			order.PutUint64(out[at:], n)
		}
	}
	return base64.StdEncoding.EncodeToString(out), nil
}
func encodeUvarintStream(ctx context.Context, in al.Inputs) (any, error) {
	values := in["values"].([]any)
	if len(values) > devTransformRows {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := raw.(string)
		if !ok || len(s) > 20 {
			return bad()
		}
		v, e := strconv.ParseUint(s, 10, 64)
		if e != nil || strconv.FormatUint(v, 10) != s {
			return bad()
		}
		out = binary.AppendUvarint(out, v)
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

const setBitLimit = 8192

func packSetBitOrdinals(ctx context.Context, in al.Inputs) (any, error) {
	n := in["byte_count"].(int64)
	if n < 0 {
		return bad()
	}
	if n > savedByteCap {
		return nil, al.Reject(al.Limit)
	}
	positions := in["positions"].([]any)
	if len(positions) > setBitLimit {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, int(n))
	for _, p := range positions {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, ok := p.(int64)
		if !ok || i < 0 || i >= n*8 {
			return bad()
		}
		mask := byte(1) << (i % 8)
		if out[i/8]&mask != 0 {
			return bad()
		}
		out[i/8] |= mask
	}
	return base64.StdEncoding.EncodeToString(out), nil
}
func unpackSetBitOrdinals(ctx context.Context, in al.Inputs) (any, error) {
	data, e := savedByteDecode(in["data"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, b := range data {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for b != 0 {
			if len(out) == setBitLimit {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, int64(i*8+bits.TrailingZeros8(b)))
			b &= b - 1
		}
	}
	return out, nil
}
