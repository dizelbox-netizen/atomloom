package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
)

const savedPacketIconCap = 256 << 10

func registerSavedPacketIcon(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_ogg_packets", "bytes_base64", al.String, al.Object, savedOggPacketRead},
		{"file.encode_ogg_packets", "stream", al.Object, al.String, savedOggPacketWrite},
		{"file.decode_pcap_packet_payloads", "bytes_base64", al.String, al.Object, savedPCAPDataRead},
		{"file.encode_pcap_packet_payloads", "capture", al.Object, al.String, savedPCAPDataWrite},
		{"image.decode_ico_rgba32", "bytes_base64", al.String, al.Object, savedICO32Read},
		{"image.encode_ico_rgba32", "image", al.Object, al.String, savedICO32Write},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedPacketIconBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedPacketIconCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedPacketIconCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedPacketIconOut(ctx context.Context, v any) (any, error) {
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
func savedPacketIconEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedPacketIconCap {
		return nil, al.Reject(al.Limit)
	}
	return savedPacketIconOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedOggPacketRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedPacketIconBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) == 0 {
		return nil, bad
	}
	serial := uint32(0)
	seq := uint32(0)
	partial := []byte{}
	pending := false
	packets := []any{}
	done := false
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if seq >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 27 || string(b[:4]) != "OggS" || b[4] != 0 || b[5]&0xf8 != 0 || b[26] == 0 {
			return nil, bad
		}
		flags := b[5]
		granule := binary.LittleEndian.Uint64(b[6:14])
		id := binary.LittleEndian.Uint32(b[14:18])
		sequence := binary.LittleEndian.Uint32(b[18:22])
		crc := binary.LittleEndian.Uint32(b[22:26])
		if sequence != seq || seq == 0 && flags&2 == 0 || seq != 0 && flags&2 != 0 || (flags&1 != 0) != pending || done {
			return nil, bad
		}
		if seq == 0 {
			serial = id
		} else if serial != id {
			return nil, bad
		}
		n := int(b[26])
		if 27+n > len(b) {
			return nil, bad
		}
		laces := b[27 : 27+n]
		size := 0
		for _, v := range laces {
			size += int(v)
		}
		end := 27 + n + size
		if end > len(b) || savedOggCRC(b[:end]) != crc {
			return nil, bad
		}
		payload := b[27+n : end]
		last := -1
		for _, v := range laces {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			partial = append(partial, payload[:int(v)]...)
			payload = payload[int(v):]
			pending = v == 255
			if !pending {
				if len(packets) >= 4096 {
					return nil, al.Reject(al.Limit)
				}
				packets = append(packets, al.Inputs{"data_base64": base64.StdEncoding.EncodeToString(partial), "granule_position": nil})
				last = len(packets) - 1
				partial = partial[:0]
			}
		}
		if last < 0 && granule != ^uint64(0) {
			return nil, bad
		}
		if last >= 0 && granule != ^uint64(0) {
			packets[last].(al.Inputs)["granule_position"] = strconv.FormatUint(granule, 10)
		}
		done = flags&4 != 0
		if done && (pending || len(b) != end) {
			return nil, bad
		}
		b = b[end:]
		seq++
	}
	if !done || pending || len(packets) == 0 {
		return nil, bad
	}
	return savedPacketIconOut(ctx, al.Inputs{"serial": int64(serial), "packets": packets})
}
func savedOggPacketWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["stream"].(al.Inputs)
	if len(in) != 1 || !ok || len(s) != 2 {
		return nil, bad
	}
	serial, sok := s["serial"].(int64)
	packets, pok := s["packets"].([]any)
	if !sok || !pok || serial < 0 || serial > 0xffffffff || len(packets) == 0 {
		return nil, bad
	}
	if len(packets) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []byte{}
	seq := uint32(0)
	for i, raw := range packets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := raw.(al.Inputs)
		if !ok || len(p) != 2 {
			return nil, bad
		}
		rawGranule, present := p["granule_position"]
		if !present {
			return nil, bad
		}
		granule := ^uint64(0)
		if rawGranule != nil {
			v, ok := rawGranule.(string)
			if !ok || len(v) > 20 {
				return nil, bad
			}
			n, e := strconv.ParseUint(v, 10, 64)
			if e != nil || strconv.FormatUint(n, 10) != v || n == ^uint64(0) {
				return nil, bad
			}
			granule = n
		}
		data, e := savedPacketIconBytes(p["data_base64"])
		if e != nil {
			return nil, e
		}
		continued := false
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if seq >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			laces := []byte{}
			take := 0
			finished := false
			for len(laces) < 255 {
				remain := len(data) - take
				if remain < 255 {
					laces = append(laces, byte(remain))
					take += remain
					finished = true
					break
				}
				laces = append(laces, 255)
				take += 255
			}
			flags := byte(0)
			if continued {
				flags |= 1
			}
			if seq == 0 {
				flags |= 2
			}
			if finished && i == len(packets)-1 {
				flags |= 4
			}
			g := ^uint64(0)
			if finished {
				g = granule
			}
			page := []byte("OggS")
			page = append(page, 0, flags)
			page = binary.LittleEndian.AppendUint64(page, g)
			page = binary.LittleEndian.AppendUint32(page, uint32(serial))
			page = binary.LittleEndian.AppendUint32(page, seq)
			page = binary.LittleEndian.AppendUint32(page, 0)
			page = append(page, byte(len(laces)))
			page = append(page, laces...)
			page = append(page, data[:take]...)
			binary.LittleEndian.PutUint32(page[22:26], savedOggCRC(page))
			out = append(out, page...)
			if len(out) > savedPacketIconCap {
				return nil, al.Reject(al.Limit)
			}
			seq++
			data = data[take:]
			if finished {
				break
			}
			continued = true
		}
	}
	return savedPacketIconEncoded(ctx, out)
}
func savedPCAPDataRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedPacketIconBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 24 {
		return nil, bad
	}
	var order binary.ByteOrder
	endian, resolution := "little", "microseconds"
	maxFrac := uint32(1000000)
	switch string(b[:4]) {
	case "\xd4\xc3\xb2\xa1":
		order = binary.LittleEndian
	case "\xa1\xb2\xc3\xd4":
		order = binary.BigEndian
		endian = "big"
	case "\x4d\x3c\xb2\xa1":
		order = binary.LittleEndian
		resolution = "nanoseconds"
		maxFrac = 1000000000
	case "\xa1\xb2\x3c\x4d":
		order = binary.BigEndian
		endian = "big"
		resolution = "nanoseconds"
		maxFrac = 1000000000
	default:
		return nil, bad
	}
	if order.Uint16(b[4:6]) != 2 || order.Uint16(b[6:8]) != 4 || order.Uint32(b[8:12]) != 0 || order.Uint32(b[12:16]) != 0 {
		return nil, bad
	}
	snap, link := order.Uint32(b[16:20]), order.Uint32(b[20:24])
	if snap == 0 || link > 65535 {
		return nil, bad
	}
	b = b[24:]
	packets := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(packets) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 16 {
			return nil, bad
		}
		sec, frac, n, orig := order.Uint32(b[:4]), order.Uint32(b[4:8]), order.Uint32(b[8:12]), order.Uint32(b[12:16])
		if frac >= maxFrac || n > snap || n > orig || uint64(n) > uint64(len(b)-16) {
			return nil, bad
		}
		packets = append(packets, al.Inputs{"seconds": int64(sec), "fraction": int64(frac), "original_length": int64(orig), "data_base64": base64.StdEncoding.EncodeToString(b[16 : 16+int(n)])})
		b = b[16+int(n):]
	}
	return savedPacketIconOut(ctx, al.Inputs{"endian": endian, "resolution": resolution, "snaplen": int64(snap), "link_type": int64(link), "packets": packets})
}
func savedPCAPDataWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	c, ok := in["capture"].(al.Inputs)
	if !ok || len(in) != 1 || len(c) != 5 {
		return nil, bad
	}
	endian, eok := c["endian"].(string)
	resolution, rok := c["resolution"].(string)
	snap, sok := c["snaplen"].(int64)
	link, lok := c["link_type"].(int64)
	packets, pok := c["packets"].([]any)
	if !eok || !rok || !sok || !lok || !pok || snap < 1 || snap > 0xffffffff || link < 0 || link > 65535 {
		return nil, bad
	}
	if len(packets) > 4096 {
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
	magic := uint32(0xa1b2c3d4)
	maxFrac := int64(1000000)
	switch resolution {
	case "microseconds":
	case "nanoseconds":
		magic = 0xa1b23c4d
		maxFrac = 1000000000
	default:
		return nil, bad
	}
	out := make([]byte, 24)
	order.PutUint32(out[:4], magic)
	order.PutUint16(out[4:6], 2)
	order.PutUint16(out[6:8], 4)
	order.PutUint32(out[16:20], uint32(snap))
	order.PutUint32(out[20:24], uint32(link))
	for _, raw := range packets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := raw.(al.Inputs)
		if !ok || len(p) != 4 {
			return nil, bad
		}
		sec, sok := p["seconds"].(int64)
		frac, fok := p["fraction"].(int64)
		orig, ook := p["original_length"].(int64)
		if !sok || !fok || !ook || sec < 0 || sec > 0xffffffff || frac < 0 || frac >= maxFrac || orig < 0 || orig > 0xffffffff {
			return nil, bad
		}
		data, e := savedPacketIconBytes(p["data_base64"])
		if e != nil {
			return nil, e
		}
		if int64(len(data)) > orig || int64(len(data)) > snap {
			return nil, bad
		}
		var b [16]byte
		for i, v := range []uint32{uint32(sec), uint32(frac), uint32(len(data)), uint32(orig)} {
			order.PutUint32(b[i*4:], v)
		}
		out = append(out, b[:]...)
		out = append(out, data...)
		if len(out) > savedPacketIconCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedPacketIconEncoded(ctx, out)
}
func savedICO32MaskOK(b []byte, w, h int64) bool {
	stride := ((w + 31) / 32) * 4
	if int64(len(b)) != stride*h {
		return false
	}
	for y := int64(0); y < h; y++ {
		for x := w; x < stride*8; x++ {
			if b[y*stride+x/8]&(1<<uint(7-x%8)) != 0 {
				return false
			}
		}
	}
	return true
}
func savedICO32Read(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedPacketIconBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 62 {
		return nil, bad
	}
	u := binary.LittleEndian.Uint16
	U := binary.LittleEndian.Uint32
	if u(b[:2]) != 0 || u(b[2:4]) != 1 || u(b[4:6]) != 1 || b[8] != 0 || b[9] != 0 || u(b[10:12]) != 1 || u(b[12:14]) != 32 || uint64(U(b[14:18])) != uint64(len(b)-22) || U(b[18:22]) != 22 {
		return nil, bad
	}
	w, h := int64(b[6]), int64(b[7])
	if w == 0 {
		w = 256
	}
	if h == 0 {
		h = 256
	}
	if w*h > 16384 {
		return nil, al.Reject(al.Limit)
	}
	d := b[22:62]
	if U(d[:4]) != 40 || int64(U(d[4:8])) != w || int64(U(d[8:12])) != 2*h || u(d[12:14]) != 1 || u(d[14:16]) != 32 || U(d[16:20]) != 0 || U(d[20:24]) != 0 && uint64(U(d[20:24])) != uint64(w*h*4) || U(d[32:36]) != 0 || U(d[36:40]) != 0 {
		return nil, bad
	}
	stride := ((w + 31) / 32) * 4
	xorSize := w * h * 4
	maskSize := stride * h
	if int64(len(b)-62) != xorSize+maskSize {
		return nil, bad
	}
	rgba := []byte{}
	mask := []byte{}
	for y := h - 1; y >= 0; y-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := b[62+y*w*4 : 62+(y+1)*w*4]
		for x := int64(0); x < w*4; x += 4 {
			rgba = append(rgba, row[x+2], row[x+1], row[x], row[x+3])
		}
		start := 62 + xorSize + y*stride
		mask = append(mask, b[start:start+stride]...)
	}
	if !savedICO32MaskOK(mask, w, h) {
		return nil, bad
	}
	return savedPacketIconOut(ctx, al.Inputs{"width": w, "height": h, "rgba_base64": base64.StdEncoding.EncodeToString(rgba), "and_mask_base64": base64.StdEncoding.EncodeToString(mask)})
}
func savedICO32Write(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 4 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	if !wok || !hok || w < 1 || w > 256 || h < 1 || h > 256 {
		return nil, bad
	}
	if w*h > 16384 {
		return nil, al.Reject(al.Limit)
	}
	rgba, e := savedPacketIconBytes(im["rgba_base64"])
	if e != nil {
		return nil, e
	}
	mask, e := savedPacketIconBytes(im["and_mask_base64"])
	if e != nil {
		return nil, e
	}
	if int64(len(rgba)) != w*h*4 || !savedICO32MaskOK(mask, w, h) {
		return nil, bad
	}
	stride := ((w + 31) / 32) * 4
	out := make([]byte, 62)
	u := binary.LittleEndian.PutUint16
	U := binary.LittleEndian.PutUint32
	u(out[2:4], 1)
	u(out[4:6], 1)
	out[6], out[7] = byte(w), byte(h)
	u(out[10:12], 1)
	u(out[12:14], 32)
	U(out[14:18], uint32(40+len(rgba)+len(mask)))
	U(out[18:22], 22)
	d := out[22:62]
	U(d[:4], 40)
	U(d[4:8], uint32(w))
	U(d[8:12], uint32(2*h))
	u(d[12:14], 1)
	u(d[14:16], 32)
	U(d[20:24], uint32(len(rgba)))
	for y := h - 1; y >= 0; y-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := rgba[y*w*4 : (y+1)*w*4]
		for x := int64(0); x < w*4; x += 4 {
			out = append(out, row[x+2], row[x+1], row[x], row[x+3])
		}
	}
	for y := h - 1; y >= 0; y-- {
		out = append(out, mask[y*stride:(y+1)*stride]...)
	}
	return savedPacketIconEncoded(ctx, out)
}
