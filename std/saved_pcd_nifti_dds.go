package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"strconv"
	"strings"
)

func registerSavedPCDNiftiDDS(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_pcd_ascii_xyz_int", al.Ports{"text": al.String}, al.Object, savedPCDRead},
		{"file.encode_pcd_ascii_xyz_int", al.Ports{"cloud": al.Object}, al.String, savedPCDWrite},
		{"file.decode_nifti1_integer_volume", al.Ports{"data": al.String}, al.Object, savedNiftiRead},
		{"file.encode_nifti1_integer_volume", al.Ports{"volume": al.Object}, al.String, savedNiftiWrite},
		{"image.decode_dds_rgba8", al.Ports{"data": al.String}, al.Object, savedDDSRead},
		{"image.encode_dds_rgba8", al.Ports{"image": al.Object}, al.String, savedDDSWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedPCDHeader(w, h int64) string {
	return fmt.Sprintf("VERSION .7\nFIELDS x y z\nSIZE 4 4 4\nTYPE I I I\nCOUNT 1 1 1\nWIDTH %d\nHEIGHT %d\nVIEWPOINT 0 0 0 1 0 0 0\nPOINTS %d\nDATA ascii\n", w, h, w*h)
}
func savedPCDRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range []byte(s) {
		if v > 126 || v < 32 && v != '\r' && v != '\n' && v != '\t' {
			return nil, bad
		}
	}
	lines := []string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) < 10 {
		return nil, bad
	}
	expected := []string{"VERSION .7", "FIELDS x y z", "SIZE 4 4 4", "TYPE I I I", "COUNT 1 1 1"}
	for i, v := range expected {
		if strings.Join(strings.Fields(lines[i]), " ") != v {
			return nil, bad
		}
	}
	number := func(line, key string) (int64, bool) {
		parts := strings.Fields(line)
		if len(parts) != 2 || parts[0] != key {
			return 0, false
		}
		n, e := strconv.ParseInt(parts[1], 10, 64)
		return n, e == nil && strconv.FormatInt(n, 10) == parts[1]
	}
	w, wok := number(lines[5], "WIDTH")
	h, hok := number(lines[6], "HEIGHT")
	n, nok := number(lines[8], "POINTS")
	if !wok || !hok || !nok || w < 1 || h < 1 || w > 4096/h || n != w*h || int64(len(lines)-10) != n || strings.Join(strings.Fields(lines[7]), " ") != "VIEWPOINT 0 0 0 1 0 0 0" || strings.Join(strings.Fields(lines[9]), " ") != "DATA ascii" {
		return nil, bad
	}
	points := []any{}
	for _, line := range lines[10:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, bad
		}
		m := al.Inputs{}
		for i, k := range []string{"x", "y", "z"} {
			n, e := strconv.ParseInt(f[i], 10, 32)
			if e != nil || strconv.FormatInt(n, 10) != f[i] {
				return nil, bad
			}
			m[k] = n
		}
		points = append(points, m)
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"width": w, "height": h, "points": points})
}
func savedPCDWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["cloud"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 3 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	rows, rok := m["points"].([]any)
	if !wok || !hok || !rok || w < 1 || h < 1 || w > 4096/h || int64(len(rows)) != w*h {
		return nil, bad
	}
	var b strings.Builder
	b.WriteString(savedPCDHeader(w, h))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := raw.(al.Inputs)
		if !ok || len(p) != 3 {
			return nil, bad
		}
		for i, k := range []string{"x", "y", "z"} {
			v, ok := p[k].(int64)
			if !ok || v < -2147483648 || v > 2147483647 {
				return nil, bad
			}
			if i != 0 {
				b.WriteByte(' ')
			}
			b.WriteString(strconv.FormatInt(v, 10))
		}
		b.WriteByte('\n')
	}
	return savedLegacyWriterText(ctx, b.String())
}
func savedNiftiShape(x, y, z, typ int64) (int64, int, bool) {
	if x < 1 || y < 1 || z < 1 || x > 32767 || y > 32767 || z > 32767 || x > 32768/y || x*y > 32768/z {
		return 0, 0, false
	}
	width := 1
	switch typ {
	case 2:
	case 4:
		width = 2
	case 8:
		width = 4
	default:
		return 0, 0, false
	}
	return x * y * z, width, true
}
func savedNiftiRead(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b) < 352 {
		return nil, bad
	}
	le := binary.LittleEndian
	short := func(i int) int64 { return int64(int16(le.Uint16(b[i:]))) }
	if le.Uint32(b) != 348 || short(40) != 3 || string(b[344:352]) != "n+1\x00\x00\x00\x00\x00" || math.Float32frombits(le.Uint32(b[108:])) != 352 || short(252) != 0 || short(254) != 0 {
		return nil, bad
	}
	for i := 48; i < 56; i += 2 {
		if short(i) != 1 {
			return nil, bad
		}
	}
	slope, inter := math.Float32frombits(le.Uint32(b[112:])), math.Float32frombits(le.Uint32(b[116:]))
	if slope != 0 && slope != 1 || inter != 0 {
		return nil, bad
	}
	x, y, z, typ := short(42), short(44), short(46), short(70)
	n, width, ok := savedNiftiShape(x, y, z, typ)
	if !ok || short(72) != int64(width*8) || int64(len(b)) != 352+n*int64(width) {
		return nil, bad
	}
	values := make([]any, 0, n)
	for i := int64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		at := 352 + i*int64(width)
		var v int64
		switch typ {
		case 2:
			v = int64(b[at])
		case 4:
			v = int64(int16(le.Uint16(b[at:])))
		case 8:
			v = int64(int32(le.Uint32(b[at:])))
		}
		values = append(values, v)
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"nx": x, "ny": y, "nz": z, "datatype": typ, "values": values})
}
func savedNiftiWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["volume"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 5 {
		return nil, bad
	}
	x, xok := m["nx"].(int64)
	y, yok := m["ny"].(int64)
	z, zok := m["nz"].(int64)
	typ, tok := m["datatype"].(int64)
	values, vok := m["values"].([]any)
	n, width, ok := savedNiftiShape(x, y, z, typ)
	if !xok || !yok || !zok || !tok || !vok || !ok || int64(len(values)) != n {
		return nil, bad
	}
	b := make([]byte, 352+n*int64(width))
	le := binary.LittleEndian
	le.PutUint32(b, 348)
	for i, v := range map[int]int64{40: 3, 42: x, 44: y, 46: z, 48: 1, 50: 1, 52: 1, 54: 1, 70: typ, 72: int64(width * 8)} {
		le.PutUint16(b[i:], uint16(v))
	}
	for i := 76; i <= 104; i += 4 {
		le.PutUint32(b[i:], math.Float32bits(1))
	}
	le.PutUint32(b[108:], math.Float32bits(352))
	le.PutUint32(b[112:], math.Float32bits(1))
	copy(b[344:], "n+1\x00")
	for i, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok {
			return nil, bad
		}
		at := 352 + i*width
		switch typ {
		case 2:
			if v < 0 || v > 255 {
				return nil, bad
			}
			b[at] = byte(v)
		case 4:
			if v < -32768 || v > 32767 {
				return nil, bad
			}
			le.PutUint16(b[at:], uint16(v))
		case 8:
			if v < -2147483648 || v > 2147483647 {
				return nil, bad
			}
			le.PutUint32(b[at:], uint32(v))
		}
	}
	return savedLegacyWriterEncoded(ctx, b)
}
func savedDDSShape(w, h int64) (int, bool) {
	if w < 1 || h < 1 || w > 32768/h {
		return 0, false
	}
	return int(w * h * 4), true
}
func savedDDSHeader(b []byte, w, h int64) {
	le := binary.LittleEndian
	copy(b, "DDS ")
	for i, v := range map[int]uint32{4: 124, 8: 0x100f, 12: uint32(h), 16: uint32(w), 20: uint32(w * 4), 76: 32, 80: 0x41, 88: 32, 92: 0xff, 96: 0xff00, 100: 0xff0000, 104: 0xff000000, 108: 0x1000} {
		le.PutUint32(b[i:], v)
	}
}
func savedDDSRead(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b) < 128 {
		return nil, bad
	}
	le := binary.LittleEndian
	w, h := int64(le.Uint32(b[16:])), int64(le.Uint32(b[12:]))
	n, ok := savedDDSShape(w, h)
	if !ok || len(b) != 128+n {
		return nil, bad
	}
	header := make([]byte, 128)
	savedDDSHeader(header, w, h)
	// The profile is deliberately a single exact uncompressed RGBA8 header.
	for i, v := range header {
		if b[i] != v {
			return nil, bad
		}
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"width": w, "height": h, "rgba_base64": base64.StdEncoding.EncodeToString(b[128:])})
}
func savedDDSWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 3 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	n, ok := savedDDSShape(w, h)
	if !wok || !hok || !ok {
		return nil, bad
	}
	pixels, e := savedLegacyWriterBytes(m["rgba_base64"])
	if e != nil {
		return nil, e
	}
	if len(pixels) != n {
		return nil, bad
	}
	b := make([]byte, 128)
	savedDDSHeader(b, w, h)
	b = append(b, pixels...)
	return savedLegacyWriterEncoded(ctx, b)
}
