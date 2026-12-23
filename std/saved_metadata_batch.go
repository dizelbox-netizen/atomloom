package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"hash/crc32"
)

const savedMetadataBytes = 256 << 10
const savedMetadataRows = 1024

func registerSavedMetadataBatch(r *al.Registry) error {
	for _, x := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"audio.inspect_flac_metadata", savedFLACMeta},
		{"audio.inspect_id3v2_frames", savedID3Frames},
		{"image.inspect_tiff_ifds", savedTIFFIFDs},
		{"file.inspect_midi_tracks", savedMIDITracks},
		{"image.inspect_psd_sections", savedPSDSections},
		{"archive.inspect_7z_start_header", saved7zHeader},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedMetadataData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedMetadataBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedMetadataBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedMetadataOutput(ctx context.Context, v any) (any, error) {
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
func savedMetaU24(v []byte) int64 { return int64(v[0])<<16 | int64(v[1])<<8 | int64(v[2]) }
func savedFLACMeta(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 42 || string(b[:4]) != "fLaC" {
		return nil, invalid
	}
	at := 4
	out := make([]any, 0)
	var info al.Inputs
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedMetadataRows {
			return nil, al.Reject(al.Limit)
		}
		if len(b)-at < 4 {
			return nil, invalid
		}
		flags := b[at]
		kind := flags & 127
		n := savedMetaU24(b[at+1 : at+4])
		if kind > 6 || n > int64(len(b)-at-4) {
			return nil, invalid
		}
		data := b[at+4 : at+4+int(n)]
		if len(out) == 0 {
			if kind != 0 || n != 34 {
				return nil, invalid
			}
			be := binary.BigEndian
			minb, maxb := be.Uint16(data[:2]), be.Uint16(data[2:4])
			minf, maxf := savedMetaU24(data[4:7]), savedMetaU24(data[7:10])
			packed := be.Uint64(data[10:18])
			rate := int64(packed >> 44)
			channels := int64((packed>>41)&7) + 1
			bits := int64((packed>>36)&31) + 1
			samples := int64(packed & ((1 << 36) - 1))
			if minb < 16 || maxb < minb || minf != 0 && maxf != 0 && minf > maxf || rate < 1 || rate > 655350 || bits < 4 || bits > 32 {
				return nil, invalid
			}
			info = al.Inputs{"min_block_samples": int64(minb), "max_block_samples": int64(maxb), "min_frame_bytes": minf, "max_frame_bytes": maxf, "sample_rate": rate, "channels": channels, "bits_per_sample": bits, "total_samples": samples}
		} else if kind == 0 {
			return nil, invalid
		}
		out = append(out, al.Inputs{"type": int64(kind), "offset": int64(at), "bytes": n, "last": flags&128 != 0})
		at += 4 + int(n)
		if flags&128 != 0 {
			return savedMetadataOutput(ctx, al.Inputs{"streaminfo": info, "blocks": out, "remaining_bytes": int64(len(b) - at)})
		}
	}
}
func savedSyncsafe(p []byte) (int64, bool) {
	var n int64
	for _, v := range p {
		if v&128 != 0 {
			return 0, false
		}
		n = n<<7 | int64(v)
	}
	return n, true
}
func savedID3Frames(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 10 || string(b[:3]) != "ID3" || b[3] != 3 && b[3] != 4 || b[4] != 0 || b[5] != 0 {
		return nil, invalid
	}
	size, ok := savedSyncsafe(b[6:10])
	if !ok || size > int64(len(b)-10) {
		return nil, invalid
	}
	end := 10 + int(size)
	at := 10
	padding := 0
	out := make([]any, 0)
	for at < end {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if b[at] == 0 {
			for _, c := range b[at:end] {
				if c != 0 {
					return nil, invalid
				}
			}
			padding = end - at
			break
		}
		if len(out) >= savedMetadataRows {
			return nil, al.Reject(al.Limit)
		}
		if end-at < 10 {
			return nil, invalid
		}
		h := b[at : at+10]
		for _, c := range h[:4] {
			if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return nil, invalid
			}
		}
		if h[8] != 0 || h[9] != 0 {
			return nil, invalid
		}
		var n int64
		if b[3] == 3 {
			n = int64(binary.BigEndian.Uint32(h[4:8]))
		} else {
			n, ok = savedSyncsafe(h[4:8])
			if !ok {
				return nil, invalid
			}
		}
		if n < 1 || n > int64(end-at-10) {
			return nil, invalid
		}
		out = append(out, al.Inputs{"id": string(h[:4]), "offset": int64(at), "bytes": n})
		at += 10 + int(n)
	}
	return savedMetadataOutput(ctx, al.Inputs{"major": int64(b[3]), "tag_bytes": size, "padding_bytes": int64(padding), "remaining_bytes": int64(len(b) - end), "frames": out})
}
func savedTIFFIFDs(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 8 {
		return nil, invalid
	}
	var order binary.ByteOrder
	endian := ""
	switch string(b[:2]) {
	case "II":
		order = binary.LittleEndian
		endian = "little"
	case "MM":
		order = binary.BigEndian
		endian = "big"
	default:
		return nil, invalid
	}
	if order.Uint16(b[2:4]) != 42 {
		return nil, invalid
	}
	at := int64(order.Uint32(b[4:8]))
	if at == 0 {
		return nil, invalid
	}
	seen := map[int64]bool{}
	type span struct{ first, last int64 }
	directories := []span{}
	values := []span{}
	out := make([]any, 0)
	total := 0
	// Classic TIFF 6.0 field types, no BigTIFF/IFD8 extension.
	sizes := []int64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}
	for at != 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= 128 {
			return nil, al.Reject(al.Limit)
		}
		if at < 8 || at%2 != 0 || at > int64(len(b)-2) || seen[at] {
			return nil, invalid
		}
		seen[at] = true
		n := int(order.Uint16(b[at : at+2]))
		if n > savedMetadataRows-total {
			return nil, al.Reject(al.Limit)
		}
		end := at + 2 + int64(n)*12
		if end+4 > int64(len(b)) {
			return nil, invalid
		}
		directories = append(directories, span{at, end + 4})
		fields := make([]any, 0, n)
		var last int64 = -1
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			p := at + 2 + int64(i)*12
			r := b[p : p+12]
			tag := int64(order.Uint16(r[:2]))
			kind := int(order.Uint16(r[2:4]))
			count := int64(order.Uint32(r[4:8]))
			if tag <= last || kind < 1 || kind >= len(sizes) || count == 0 {
				return nil, invalid
			}
			last = tag
			size := count * sizes[kind]
			var offset any
			if size > 4 {
				off := int64(order.Uint32(r[8:12]))
				if off < 8 || off%2 != 0 || off > int64(len(b)) || size > int64(len(b))-off {
					return nil, invalid
				}
				offset = off
				values = append(values, span{off, off + size})
			}
			fields = append(fields, al.Inputs{"tag": tag, "type": int64(kind), "count": count, "bytes": size, "value_offset": offset})
		}
		total += n
		out = append(out, al.Inputs{"offset": at, "fields": fields})
		at = int64(order.Uint32(b[end : end+4]))
	}
	for i, d := range directories {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, q := range directories[:i] {
			if d.first < q.last && q.first < d.last {
				return nil, invalid
			}
		}
		for _, q := range values {
			if d.first < q.last && q.first < d.last {
				return nil, invalid
			}
		}
	}
	return savedMetadataOutput(ctx, al.Inputs{"endian": endian, "ifds": out})
}
func savedMIDITracks(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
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
	if n > savedMetadataRows {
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
	out := make([]any, 0, int(n))
	at := 14
	for i := 0; i < int(n); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(b)-at < 8 || string(b[at:at+4]) != "MTrk" {
			return nil, invalid
		}
		size := int64(be.Uint32(b[at+4 : at+8]))
		if size > int64(len(b)-at-8) {
			return nil, invalid
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "offset": int64(at), "bytes": size})
		at += 8 + int(size)
	}
	if at != len(b) {
		return nil, invalid
	}
	return savedMetadataOutput(ctx, al.Inputs{"format": int64(format), "timing": timing, "tracks": out})
}
func savedPSDSections(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	be := binary.BigEndian
	if len(b) < 40 || string(b[:4]) != "8BPS" || be.Uint16(b[4:6]) != 1 || !bytes.Equal(b[6:12], make([]byte, 6)) {
		return nil, invalid
	}
	channels, h, w, depth, mode := be.Uint16(b[12:14]), be.Uint32(b[14:18]), be.Uint32(b[18:22]), be.Uint16(b[22:24]), be.Uint16(b[24:26])
	if channels < 1 || channels > 56 || w < 1 || w > 30000 || h < 1 || h > 30000 || depth != 1 && depth != 8 && depth != 16 && depth != 32 {
		return nil, invalid
	}
	switch mode {
	case 0, 1, 2, 3, 4, 7, 8, 9:
	default:
		return nil, invalid
	}
	at := 26
	sections := make([]any, 0, 4)
	for _, name := range []string{"color_mode_data", "image_resources", "layer_mask_info"} {
		if len(b)-at < 4 {
			return nil, invalid
		}
		size := int64(be.Uint32(b[at : at+4]))
		at += 4
		if size > int64(len(b)-at) {
			return nil, invalid
		}
		sections = append(sections, al.Inputs{"section": name, "offset": int64(at), "bytes": size})
		at += int(size)
	}
	if len(b)-at < 2 {
		return nil, invalid
	}
	compression := be.Uint16(b[at : at+2])
	if compression > 3 {
		return nil, invalid
	}
	sections = append(sections, al.Inputs{"section": "image_data", "offset": int64(at + 2), "bytes": int64(len(b) - at - 2)})
	return savedMetadataOutput(ctx, al.Inputs{"width": int64(w), "height": int64(h), "channels": int64(channels), "depth": int64(depth), "color_mode": int64(mode), "compression": int64(compression), "sections": sections})
}
func saved7zHeader(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedMetadataData(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	le := binary.LittleEndian
	if len(b) < 32 || !bytes.Equal(b[:6], []byte{0x37, 0x7a, 0xbc, 0xaf, 0x27, 0x1c}) || b[6] != 0 || b[7] > 4 {
		return nil, invalid
	}
	startCRC := le.Uint32(b[8:12])
	if crc32.ChecksumIEEE(b[12:32]) != startCRC {
		return nil, invalid
	}
	offset, size := le.Uint64(b[12:20]), le.Uint64(b[20:28])
	crc := le.Uint32(b[28:32])
	if offset > uint64(len(b)-32) || size > uint64(len(b)-32)-offset || offset+size != uint64(len(b)-32) {
		return nil, invalid
	}
	if crc32.ChecksumIEEE(b[32+offset:]) != crc {
		return nil, invalid
	}
	return savedMetadataOutput(ctx, al.Inputs{"version_minor": int64(b[7]), "next_header_offset": int64(32 + offset), "next_header_bytes": int64(size), "start_header_crc32": int64(startCRC), "next_header_crc32": int64(crc)})
}
