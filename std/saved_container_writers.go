package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
)

const savedContainerWriterCap = 256 << 10

func registerSavedContainerWriters(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_iso_bmff_boxes", "bytes_base64", al.String, al.Records, savedBMFFRead},
		{"file.encode_iso_bmff_boxes", "records", al.Records, al.String, savedBMFFWrite},
		{"file.decode_ebml_elements", "bytes_base64", al.String, al.Records, savedEBMLRead},
		{"file.encode_ebml_elements", "records", al.Records, al.String, savedEBMLWrite},
		{"file.decode_pcapng_enhanced_packets", "bytes_base64", al.String, al.Object, savedPCAPNGRead},
		{"file.encode_pcapng_enhanced_packets", "capture", al.Object, al.String, savedPCAPNGWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedContainerWriterBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedContainerWriterCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedContainerWriterCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedContainerWriterOut(ctx context.Context, v any) (any, error) {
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
func savedContainerWriterRows(ctx context.Context, in al.Inputs) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(r) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	return r, nil
}
func savedBMFFType(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
func savedBMFFRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedContainerWriterBytes(in["bytes_base64"])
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
		if len(b) < 8 {
			return nil, bad
		}
		n := uint64(binary.BigEndian.Uint32(b[:4]))
		tag := string(b[4:8])
		if !savedBMFFType(tag) {
			return nil, bad
		}
		head := uint64(8)
		mode := "32"
		if n == 1 {
			if len(b) < 16 {
				return nil, bad
			}
			n = binary.BigEndian.Uint64(b[8:16])
			head = 16
			mode = "64"
		} else if n == 0 {
			n = uint64(len(b))
			mode = "rest"
		}
		if n < head || n > uint64(len(b)) || tag == "uuid" && n-head < 16 {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"type": tag, "size_mode": mode, "data_base64": base64.StdEncoding.EncodeToString(b[head:n])})
		b = b[n:]
	}
	return savedContainerWriterOut(ctx, rows)
}
func savedBMFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedContainerWriterRows(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []byte{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		tag, tok := r["type"].(string)
		mode, mok := r["size_mode"].(string)
		if !tok || !mok || !savedBMFFType(tag) {
			return nil, bad
		}
		b, e := savedContainerWriterBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		if tag == "uuid" && len(b) < 16 {
			return nil, bad
		}
		switch mode {
		case "32":
			out = binary.BigEndian.AppendUint32(out, uint32(len(b)+8))
			out = append(out, tag...)
		case "64":
			out = binary.BigEndian.AppendUint32(out, 1)
			out = append(out, tag...)
			out = binary.BigEndian.AppendUint64(out, uint64(len(b)+16))
		case "rest":
			if i != len(rows)-1 {
				return nil, bad
			}
			out = binary.BigEndian.AppendUint32(out, 0)
			out = append(out, tag...)
		default:
			return nil, bad
		}
		out = append(out, b...)
		if len(out) > savedContainerWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedContainerWriterOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedEBMLVint(b []byte, max int) (uint64, int, bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	w := 1
	mask := byte(0x80)
	for b[0]&mask == 0 {
		w++
		mask >>= 1
	}
	if w > max || w > len(b) {
		return 0, 0, false
	}
	v := uint64(b[0] & (mask - 1))
	for _, c := range b[1:w] {
		v = v<<8 | uint64(c)
	}
	return v, w, true
}
func savedEBMLID(b []byte) (int, bool) {
	v, w, ok := savedEBMLVint(b, 4)
	if !ok || v == 0 || v == (uint64(1)<<uint(7*w))-1 || w > 1 && v < (uint64(1)<<uint(7*(w-1)))-1 {
		return 0, false
	}
	return w, true
}
func savedEBMLRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedContainerWriterBytes(in["bytes_base64"])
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
		iw, ok := savedEBMLID(b)
		if !ok {
			return nil, bad
		}
		id := hex.EncodeToString(b[:iw])
		b = b[iw:]
		n, sw, ok := savedEBMLVint(b, 8)
		if !ok || n == (uint64(1)<<uint(7*sw))-1 || n > uint64(len(b)-sw) {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"id_hex": id, "size_bytes": int64(sw), "data_base64": base64.StdEncoding.EncodeToString(b[sw : uint64(sw)+n])})
		b = b[uint64(sw)+n:]
	}
	return savedContainerWriterOut(ctx, rows)
}
func savedEBMLWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedContainerWriterRows(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []byte{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		id, iok := r["id_hex"].(string)
		sw, sok := r["size_bytes"].(int64)
		if !iok || !sok || len(id) < 2 || len(id) > 8 || sw < 1 || sw > 8 {
			return nil, bad
		}
		ib, e := hex.DecodeString(id)
		if e != nil || hex.EncodeToString(ib) != id {
			return nil, bad
		}
		w, ok := savedEBMLID(ib)
		if !ok || w != len(ib) {
			return nil, bad
		}
		data, e := savedContainerWriterBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		max := uint64(1) << uint(7*sw)
		if uint64(len(data)) >= max-1 {
			return nil, bad
		}
		v := max | uint64(len(data))
		var a [8]byte
		binary.BigEndian.PutUint64(a[:], v)
		out = append(out, ib...)
		out = append(out, a[8-sw:]...)
		out = append(out, data...)
		if len(out) > savedContainerWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedContainerWriterOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedPCAPNGRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedContainerWriterBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 28 || binary.BigEndian.Uint32(b[:4]) != 0x0a0d0d0a {
		return nil, bad
	}
	var order binary.ByteOrder
	endian := "little"
	if binary.LittleEndian.Uint32(b[8:12]) == 0x1a2b3c4d {
		order = binary.LittleEndian
	} else if binary.BigEndian.Uint32(b[8:12]) == 0x1a2b3c4d {
		order = binary.BigEndian
		endian = "big"
	} else {
		return nil, bad
	}
	if order.Uint32(b[4:8]) != 28 || order.Uint16(b[12:14]) != 1 || order.Uint16(b[14:16]) != 0 || order.Uint64(b[16:24]) != ^uint64(0) || order.Uint32(b[24:28]) != 28 {
		return nil, bad
	}
	b = b[28:]
	interfaces := []any{}
	snap := []uint32{}
	packets := []any{}
	seenPackets := false
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(b) < 12 {
			return nil, bad
		}
		typ, n := order.Uint32(b[:4]), uint64(order.Uint32(b[4:8]))
		if n < 12 || n%4 != 0 || n > uint64(len(b)) || uint64(order.Uint32(b[n-4:n])) != n {
			return nil, bad
		}
		body := b[8 : n-4]
		b = b[n:]
		switch typ {
		case 1:
			if seenPackets || len(body) != 8 || order.Uint16(body[2:4]) != 0 {
				return nil, bad
			}
			if len(interfaces) >= 256 {
				return nil, al.Reject(al.Limit)
			}
			sl := order.Uint32(body[4:8])
			snap = append(snap, sl)
			interfaces = append(interfaces, al.Inputs{"link_type": int64(order.Uint16(body[:2])), "snap_length": int64(sl)})
		case 6:
			seenPackets = true
			if len(body) < 20 {
				return nil, bad
			}
			if len(packets) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			id := uint64(order.Uint32(body[:4]))
			ticks := uint64(order.Uint32(body[4:8]))<<32 | uint64(order.Uint32(body[8:12]))
			caplen, orig := uint64(order.Uint32(body[12:16])), uint64(order.Uint32(body[16:20]))
			padded := (caplen + 3) &^ uint64(3)
			if id >= uint64(len(interfaces)) || caplen > orig || snap[id] != 0 && caplen > uint64(snap[id]) || 20+padded != uint64(len(body)) {
				return nil, bad
			}
			for _, c := range body[20+caplen:] {
				if c != 0 {
					return nil, bad
				}
			}
			packets = append(packets, al.Inputs{"interface": int64(id), "timestamp_ticks": strconv.FormatUint(ticks, 10), "original_length": int64(orig), "data_base64": base64.StdEncoding.EncodeToString(body[20 : 20+caplen])})
		default:
			return nil, bad
		}
	}
	return savedContainerWriterOut(ctx, al.Inputs{"endian": endian, "interfaces": interfaces, "packets": packets})
}
func savedPCAPNGWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	c, ok := in["capture"].(al.Inputs)
	if len(in) != 1 || !ok || len(c) != 3 {
		return nil, bad
	}
	endian, eok := c["endian"].(string)
	interfaces, iok := c["interfaces"].([]any)
	packets, pok := c["packets"].([]any)
	if !eok || !iok || !pok {
		return nil, bad
	}
	if len(interfaces) > 256 || len(packets) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var order binary.ByteOrder
	switch endian {
	case "little":
		order = binary.LittleEndian
	case "big":
		order = binary.BigEndian
	default:
		return nil, bad
	}
	out := []byte{}
	append32 := func(dst []byte, v uint32) []byte {
		var a [4]byte
		order.PutUint32(a[:], v)
		return append(dst, a[:]...)
	}
	append16 := func(dst []byte, v uint16) []byte {
		var a [2]byte
		order.PutUint16(a[:], v)
		return append(dst, a[:]...)
	}
	emit := func(typ uint32, body []byte) error {
		n := uint32(len(body) + 12)
		if len(out)+int(n) > savedContainerWriterCap {
			return al.Reject(al.Limit)
		}
		out = append32(out, typ)
		out = append32(out, n)
		out = append(out, body...)
		out = append32(out, n)
		return nil
	}
	body := append32(nil, 0x1a2b3c4d)
	body = append16(body, 1)
	body = append16(body, 0)
	body = append32(body, 0xffffffff)
	body = append32(body, 0xffffffff)
	if e := emit(0x0a0d0d0a, body); e != nil {
		return nil, e
	}
	snaps := []int64{}
	for _, raw := range interfaces {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		link, lok := r["link_type"].(int64)
		snap, sok := r["snap_length"].(int64)
		if !lok || !sok || link < 0 || link > 65535 || snap < 0 || snap > 0xffffffff {
			return nil, bad
		}
		snaps = append(snaps, snap)
		b := append16(nil, uint16(link))
		b = append16(b, 0)
		b = append32(b, uint32(snap))
		if e := emit(1, b); e != nil {
			return nil, e
		}
	}
	for _, raw := range packets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, bad
		}
		id, iok := r["interface"].(int64)
		ticks, tok := r["timestamp_ticks"].(string)
		orig, ook := r["original_length"].(int64)
		if !iok || !tok || !ook || id < 0 || id >= int64(len(snaps)) || orig < 0 || orig > 0xffffffff || len(ticks) > 20 {
			return nil, bad
		}
		ts, e := strconv.ParseUint(ticks, 10, 64)
		if e != nil || strconv.FormatUint(ts, 10) != ticks {
			return nil, bad
		}
		data, e := savedContainerWriterBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		if int64(len(data)) > orig || snaps[id] != 0 && int64(len(data)) > snaps[id] {
			return nil, bad
		}
		b := append32(nil, uint32(id))
		b = append32(b, uint32(ts>>32))
		b = append32(b, uint32(ts))
		b = append32(b, uint32(len(data)))
		b = append32(b, uint32(orig))
		b = append(b, data...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		if e := emit(6, b); e != nil {
			return nil, e
		}
	}
	return savedContainerWriterOut(ctx, base64.StdEncoding.EncodeToString(out))
}
