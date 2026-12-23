package std

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedContainerBytes = 256 << 10
const savedContainerRows = 1024

func registerSavedContainerBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		out        al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"image.inspect_gif_frames", "data", al.Object, savedGIFFrames},
		{"image.inspect_ico_directory", "data", al.Records, savedICODirectory},
		{"file.inspect_ogg_pages", "data", al.Records, savedOggPages},
		{"file.inspect_pcap_records", "data", al.Object, savedPCAPRecords},
		{"encoding.ascii85_decode_bytes", "text", al.String, savedASCII85},
		{"archive.cpio_newc_content_manifest", "data", al.Records, savedCPIOManifest},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedContainerData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedContainerBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedContainerBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedContainerOutput(ctx context.Context, v any) (any, error) {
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
func savedGIFFrames(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedContainerData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 14 || string(b[:6]) != "GIF87a" && string(b[:6]) != "GIF89a" {
		return nil, invalid
	}
	le := binary.LittleEndian
	w, h := int(le.Uint16(b[6:8])), int(le.Uint16(b[8:10]))
	if w == 0 || h == 0 {
		return nil, invalid
	}
	at := 13
	global := 0
	if b[10]&0x80 != 0 {
		global = 1 << (int(b[10]&7) + 1)
		at += 3 * global
		if at > len(b) || int(b[11]) >= global {
			return nil, invalid
		}
	}
	out := make([]any, 0)
	var gce bool
	var delay, disposal int64
	var transparent any
	subblocks := func() (int, error) {
		total := 0
		for {
			if ctx.Err() != nil {
				return 0, al.Reject(al.Canceled)
			}
			if at >= len(b) {
				return 0, invalid
			}
			n := int(b[at])
			at++
			if n == 0 {
				return total, nil
			}
			if n > len(b)-at {
				return 0, invalid
			}
			at += n
			total += n
		}
	}
	for at < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch b[at] {
		case 0x3b:
			if at+1 != len(b) || gce || len(out) == 0 {
				return nil, invalid
			}
			return savedContainerOutput(ctx, al.Inputs{"version": string(b[3:6]), "width": int64(w), "height": int64(h), "frames": out})
		case 0x21:
			if string(b[:6]) != "GIF89a" || at+2 > len(b) {
				return nil, invalid
			}
			label := b[at+1]
			at += 2
			switch label {
			case 0xf9:
				if gce || len(b)-at < 6 || b[at] != 4 || b[at+5] != 0 {
					return nil, invalid
				}
				flag := b[at+1]
				if flag&0xe0 != 0 || flag&0x1c > 12 {
					return nil, invalid
				}
				disposal = int64((flag >> 2) & 7)
				delay = int64(le.Uint16(b[at+2 : at+4]))
				transparent = nil
				if flag&1 != 0 {
					transparent = int64(b[at+4])
				}
				gce = true
				at += 6
			case 0xff:
				if at+12 > len(b) || b[at] != 11 {
					return nil, invalid
				}
				at += 12
				if _, e := subblocks(); e != nil {
					return nil, e
				}
			case 0xfe:
				if _, e := subblocks(); e != nil {
					return nil, e
				}
			default:
				return nil, invalid
			}
		case 0x2c:
			if len(out) >= savedContainerRows {
				return nil, al.Reject(al.Limit)
			}
			if len(b)-at < 10 {
				return nil, invalid
			}
			x, y := int(le.Uint16(b[at+1:at+3])), int(le.Uint16(b[at+3:at+5]))
			fw, fh := int(le.Uint16(b[at+5:at+7])), int(le.Uint16(b[at+7:at+9]))
			flags := b[at+9]
			at += 10
			if fw == 0 || fh == 0 || x+fw > w || y+fh > h || flags&0x18 != 0 {
				return nil, invalid
			}
			palette := global
			if flags&0x80 != 0 {
				palette = 1 << (int(flags&7) + 1)
				at += 3 * palette
			}
			if palette == 0 || at >= len(b) || b[at] < 2 || b[at] > 8 {
				return nil, invalid
			}
			if t, ok := transparent.(int64); ok && t >= int64(palette) {
				return nil, invalid
			}
			at++
			n, e := subblocks()
			if e != nil {
				return nil, e
			}
			if n == 0 {
				return nil, invalid
			}
			out = append(out, al.Inputs{"ordinal": int64(len(out)), "left": int64(x), "top": int64(y), "width": int64(fw), "height": int64(fh), "delay_centiseconds": delay, "disposal": disposal, "transparent_index": transparent, "interlaced": flags&0x40 != 0, "compressed_bytes": int64(n)})
			gce = false
			delay = 0
			disposal = 0
			transparent = nil
		default:
			return nil, invalid
		}
	}
	return nil, invalid
}
func savedICODirectory(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedContainerData(ctx, in)
	if e != nil {
		return nil, e
	}
	le := binary.LittleEndian
	invalid := al.Reject(al.Invalid)
	if len(b) < 6 || le.Uint16(b[:2]) != 0 || le.Uint16(b[2:4]) != 1 {
		return nil, invalid
	}
	count := int(le.Uint16(b[4:6]))
	if count < 1 {
		return nil, invalid
	}
	if count > 256 {
		return nil, al.Reject(al.Limit)
	}
	header := 6 + 16*count
	if header > len(b) {
		return nil, invalid
	}
	type span struct{ a, b int64 }
	ranges := make([]span, 0, count)
	out := make([]any, 0, count)
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := b[6+16*i : 22+16*i]
		if r[3] != 0 {
			return nil, invalid
		}
		w, h := int64(r[0]), int64(r[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size, offset := int64(le.Uint32(r[8:12])), int64(le.Uint32(r[12:16]))
		if offset < int64(header) || offset > int64(len(b)) || size < 4 || size > int64(len(b))-offset {
			return nil, invalid
		}
		raw := b[offset : offset+size]
		kind := ""
		if bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
			kind = "png"
		} else {
			n := int64(le.Uint32(raw[:4]))
			if n != 12 && n != 40 && n != 52 && n != 56 && n != 108 && n != 124 || n > size {
				return nil, invalid
			}
			kind = "dib"
		}
		ranges = append(ranges, span{offset, offset + size})
		out = append(out, al.Inputs{"ordinal": int64(i), "width": w, "height": h, "colors": int64(r[2]), "planes": int64(le.Uint16(r[4:6])), "bits_per_pixel": int64(le.Uint16(r[6:8])), "offset": offset, "bytes": size, "kind": kind})
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].a < ranges[j].a })
	for i := 1; i < len(ranges); i++ {
		if ranges[i].a < ranges[i-1].b {
			return nil, invalid
		}
	}
	return savedContainerOutput(ctx, out)
}
func savedOggCRC(b []byte) uint32 {
	var crc uint32
	for i, v := range b {
		if i >= 22 && i < 26 {
			v = 0
		}
		crc ^= uint32(v) << 24
		for j := 0; j < 8; j++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
func savedOggPages(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedContainerData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) == 0 {
		return nil, invalid
	}
	le := binary.LittleEndian
	out := make([]any, 0)
	for at := 0; at < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedContainerRows {
			return nil, al.Reject(al.Limit)
		}
		if len(b)-at < 27 || string(b[at:at+4]) != "OggS" || b[at+4] != 0 || b[at+5]&0xf8 != 0 {
			return nil, invalid
		}
		segments := int(b[at+26])
		start := at + 27 + segments
		if start > len(b) {
			return nil, invalid
		}
		size := 0
		for _, v := range b[at+27 : start] {
			size += int(v)
		}
		end := start + size
		if end > len(b) {
			return nil, invalid
		}
		want := le.Uint32(b[at+22 : at+26])
		if savedOggCRC(b[at:end]) != want {
			return nil, invalid
		}
		// Granule is a codec-defined unsigned 64-bit pattern, kept as a hex
		// string to preserve the exact all-ones sentinel without int overflow.
		granule := hex.EncodeToString(b[at+6 : at+14])
		flag := b[at+5]
		out = append(out, al.Inputs{"ordinal": int64(len(out)), "offset": int64(at), "serial": int64(le.Uint32(b[at+14 : at+18])), "sequence": int64(le.Uint32(b[at+18 : at+22])), "granule_le_hex": granule, "continued": flag&1 != 0, "bos": flag&2 != 0, "eos": flag&4 != 0, "segments": int64(segments), "payload_bytes": int64(size), "crc32": int64(want)})
		at = end
	}
	return savedContainerOutput(ctx, out)
}
func savedPCAPRecords(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedContainerData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 24 {
		return nil, invalid
	}
	var order binary.ByteOrder
	resolution := ""
	maxfrac := uint32(1000000)
	switch string(b[:4]) {
	case "\xd4\xc3\xb2\xa1":
		order = binary.LittleEndian
		resolution = "microseconds"
	case "\xa1\xb2\xc3\xd4":
		order = binary.BigEndian
		resolution = "microseconds"
	case "\x4d\x3c\xb2\xa1":
		order = binary.LittleEndian
		resolution = "nanoseconds"
		maxfrac = 1000000000
	case "\xa1\xb2\x3c\x4d":
		order = binary.BigEndian
		resolution = "nanoseconds"
		maxfrac = 1000000000
	default:
		return nil, invalid
	}
	if order.Uint16(b[4:6]) != 2 || order.Uint16(b[6:8]) != 4 || order.Uint32(b[8:12]) != 0 || order.Uint32(b[12:16]) != 0 {
		return nil, invalid
	}
	snap := order.Uint32(b[16:20])
	link := order.Uint32(b[20:24])
	if snap == 0 || link > 65535 {
		return nil, invalid
	}
	out := make([]any, 0)
	for at := 24; at < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedContainerRows {
			return nil, al.Reject(al.Limit)
		}
		if len(b)-at < 16 {
			return nil, invalid
		}
		r := b[at : at+16]
		sec, frac, got, orig := order.Uint32(r[:4]), order.Uint32(r[4:8]), order.Uint32(r[8:12]), order.Uint32(r[12:16])
		if frac >= maxfrac || got > snap || got > orig || int64(got) > int64(len(b)-at-16) {
			return nil, invalid
		}
		out = append(out, al.Inputs{"ordinal": int64(len(out)), "seconds": int64(sec), "fraction": int64(frac), "captured_bytes": int64(got), "original_bytes": int64(orig)})
		at += 16 + int(got)
	}
	return savedContainerOutput(ctx, al.Inputs{"resolution": resolution, "snaplen": int64(snap), "link_type": int64(link), "records": out})
}
func savedASCII85(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedContainerBytes {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	if len(s) < 4 || s[:2] != "<~" || s[len(s)-2:] != "~>" {
		return nil, invalid
	}
	out := make([]byte, 0, len(s))
	var acc uint64
	count := 0
	emit := func(n int) error {
		if acc > 0xffffffff {
			return invalid
		}
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(acc))
		out = append(out, b[:n]...)
		if len(out) > savedContainerBytes {
			return al.Reject(al.Limit)
		}
		acc = 0
		count = 0
		return nil
	}
	for _, c := range []byte(s[2 : len(s)-2]) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			continue
		}
		if c == 'z' {
			if count != 0 {
				return nil, invalid
			}
			if e := emit(4); e != nil {
				return nil, e
			}
			continue
		}
		if c < '!' || c > 'u' {
			return nil, invalid
		}
		acc = acc*85 + uint64(c-'!')
		count++
		if count == 5 {
			if e := emit(4); e != nil {
				return nil, e
			}
		}
	}
	if count == 1 {
		return nil, invalid
	}
	if count > 1 {
		n := count - 1
		for i := count; i < 5; i++ {
			acc = acc*85 + 84
		}
		if e := emit(n); e != nil {
			return nil, e
		}
	}
	return savedContainerOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedCPIOManifest(ctx context.Context, in al.Inputs) (any, error) {
	data, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	e := cpioNewcScan(ctx, data, func(path, kind string, payload []byte) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		row := al.Inputs{"path": path, "kind": kind, "bytes": int64(len(payload)), "sha256": nil}
		if kind == "file" {
			sum := sha256.Sum256(payload)
			row["sha256"] = hex.EncodeToString(sum[:])
		}
		out = append(out, row)
		return nil
	})
	if e != nil {
		return nil, e
	}
	sort.Slice(out, func(i, j int) bool { return out[i].(al.Inputs)["path"].(string) < out[j].(al.Inputs)["path"].(string) })
	return savedContainerOutput(ctx, out)
}
