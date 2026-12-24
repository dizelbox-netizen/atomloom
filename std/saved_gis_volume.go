package std

import (
	"context"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"strconv"
	"strings"
)

func registerSavedGISVolume(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_esri_ascii_grid_int", al.Ports{"text": al.String}, al.Object, savedESRIGridRead},
		{"file.encode_esri_ascii_grid_int", al.Ports{"grid": al.Object}, al.String, savedESRIGridWrite},
		{"file.decode_esri_shapefile_point_records", al.Ports{"data": al.String}, al.Records, savedSHPPointRead},
		{"file.encode_esri_shapefile_point_records", al.Ports{"records": al.Records}, al.String, savedSHPPointWrite},
		{"file.decode_mrc_integer_volume", al.Ports{"data": al.String}, al.Object, savedMRCRead},
		{"file.encode_mrc_integer_volume", al.Ports{"volume": al.Object}, al.String, savedMRCWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}

var savedESRIKeys = []string{"ncols", "nrows", "xllcorner", "yllcorner", "cellsize", "nodata_value"}

func savedESRIInteger(s string) (int64, bool) {
	v, e := strconv.ParseInt(s, 10, 64)
	return v, e == nil && strconv.FormatInt(v, 10) == s
}
func savedESRIGridRead(ctx context.Context, in al.Inputs) (any, error) {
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
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 7 {
		return nil, bad
	}
	m := al.Inputs{}
	for i, k := range savedESRIKeys {
		f := strings.Fields(lines[i])
		if len(f) != 2 || strings.ToLower(f[0]) != k {
			return nil, bad
		}
		n, ok := savedESRIInteger(f[1])
		if !ok {
			return nil, bad
		}
		m[k] = n
	}
	w, h, cell := m["ncols"].(int64), m["nrows"].(int64), m["cellsize"].(int64)
	if w < 1 || h < 1 || w > 32768/h || cell < 1 || int64(len(lines)-6) != h {
		return nil, bad
	}
	values := make([]any, 0, w*h)
	for _, line := range lines[6:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := strings.Fields(line)
		if int64(len(f)) != w {
			return nil, bad
		}
		for _, s := range f {
			n, ok := savedESRIInteger(s)
			if !ok {
				return nil, bad
			}
			values = append(values, n)
		}
	}
	m["values"] = values
	return savedLegacyWriterOut(ctx, m)
}
func savedESRIGridWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["grid"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 7 {
		return nil, bad
	}
	var b strings.Builder
	for _, k := range savedESRIKeys {
		n, ok := m[k].(int64)
		if !ok {
			return nil, bad
		}
		label := k
		if k == "nodata_value" {
			label = "NODATA_value"
		}
		fmt.Fprintf(&b, "%s %d\n", label, n)
	}
	w, h, cell := m["ncols"].(int64), m["nrows"].(int64), m["cellsize"].(int64)
	values, vok := m["values"].([]any)
	if !vok || w < 1 || h < 1 || w > 32768/h || cell < 1 || int64(len(values)) != w*h {
		return nil, bad
	}
	for i, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := raw.(int64)
		if !ok {
			return nil, bad
		}
		s := strconv.FormatInt(n, 10)
		if b.Len()+len(s)+1 > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		b.WriteString(s)
		if int64(i+1)%w == 0 {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	return savedLegacyWriterText(ctx, b.String())
}

const savedSHPExact = 9007199254740991

func savedSHPInt(bits uint64) (int64, bool) {
	f := math.Float64frombits(bits)
	if math.IsNaN(f) || math.IsInf(f, 0) || f < -savedSHPExact || f > savedSHPExact || math.Trunc(f) != f {
		return 0, false
	}
	return int64(f), true
}
func savedSHPBounds(bounds *[4]int64, x, y int64, first bool) {
	if first || x < bounds[0] {
		bounds[0] = x
	}
	if first || y < bounds[1] {
		bounds[1] = y
	}
	if first || x > bounds[2] {
		bounds[2] = x
	}
	if first || y > bounds[3] {
		bounds[3] = y
	}
}
func savedSHPPointRead(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b) < 100 || (len(b)-100)%28 != 0 || (len(b)-100)/28 > 4096 {
		return nil, bad
	}
	be, le := binary.BigEndian, binary.LittleEndian
	if be.Uint32(b) != 9994 || be.Uint32(b[24:]) != uint32(len(b)/2) || le.Uint32(b[28:]) != 1000 || le.Uint32(b[32:]) != 1 {
		return nil, bad
	}
	for _, v := range b[4:24] {
		if v != 0 {
			return nil, bad
		}
	}
	for _, v := range b[68:100] {
		if v != 0 {
			return nil, bad
		}
	}
	var header, bounds [4]int64
	for i := range header {
		v, ok := savedSHPInt(le.Uint64(b[36+i*8:]))
		if !ok {
			return nil, bad
		}
		header[i] = v
	}
	rows := []any{}
	for at := 100; at < len(b); at += 28 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if be.Uint32(b[at:]) != uint32(len(rows)+1) || be.Uint32(b[at+4:]) != 10 || le.Uint32(b[at+8:]) != 1 {
			return nil, bad
		}
		x, xok := savedSHPInt(le.Uint64(b[at+12:]))
		y, yok := savedSHPInt(le.Uint64(b[at+20:]))
		if !xok || !yok {
			return nil, bad
		}
		savedSHPBounds(&bounds, x, y, len(rows) == 0)
		rows = append(rows, al.Inputs{"x": x, "y": y})
	}
	if bounds != header {
		return nil, bad
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedSHPPointWrite(ctx context.Context, in al.Inputs) (any, error) {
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
	b := make([]byte, 100+28*len(rows))
	be, le := binary.BigEndian, binary.LittleEndian
	be.PutUint32(b, 9994)
	be.PutUint32(b[24:], uint32(len(b)/2))
	le.PutUint32(b[28:], 1000)
	le.PutUint32(b[32:], 1)
	var bounds [4]int64
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		x, xok := row["x"].(int64)
		y, yok := row["y"].(int64)
		if !xok || !yok || x < -savedSHPExact || x > savedSHPExact || y < -savedSHPExact || y > savedSHPExact {
			return nil, bad
		}
		savedSHPBounds(&bounds, x, y, i == 0)
		at := 100 + 28*i
		be.PutUint32(b[at:], uint32(i+1))
		be.PutUint32(b[at+4:], 10)
		le.PutUint32(b[at+8:], 1)
		le.PutUint64(b[at+12:], math.Float64bits(float64(x)))
		le.PutUint64(b[at+20:], math.Float64bits(float64(y)))
	}
	for i, v := range bounds {
		le.PutUint64(b[36+i*8:], math.Float64bits(float64(v)))
	}
	return savedLegacyWriterEncoded(ctx, b)
}
func savedMRCShape(x, y, z, mode int64) (int64, int, bool) {
	if x < 1 || y < 1 || z < 1 || x > 32768/y || x*y > 32768/z {
		return 0, 0, false
	}
	width := 2
	if mode == 0 {
		width = 1
	} else if mode != 1 && mode != 6 {
		return 0, 0, false
	}
	return x * y * z, width, true
}
func savedMRCRead(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b) < 1024 {
		return nil, bad
	}
	le := binary.LittleEndian
	word := func(i int) int64 { return int64(int32(le.Uint32(b[i:]))) }
	x, y, z, mode := word(0), word(4), word(8), word(12)
	n, width, ok := savedMRCShape(x, y, z, mode)
	if !ok || int64(len(b)) != 1024+n*int64(width) || word(16) != 0 || word(20) != 0 || word(24) != 0 || word(28) != x || word(32) != y || word(36) != z || word(64) != 1 || word(68) != 2 || word(72) != 3 || word(88) != 1 || word(92) != 0 || word(108) != 20140 || string(b[208:212]) != "MAP " || string(b[212:216]) != "DA\x00\x00" {
		return nil, bad
	}
	values := make([]any, 0, n)
	for i := int64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		at := 1024 + i*int64(width)
		var v int64
		if mode == 0 {
			v = int64(int8(b[at]))
		} else if mode == 1 {
			v = int64(int16(le.Uint16(b[at:])))
		} else {
			v = int64(le.Uint16(b[at:]))
		}
		values = append(values, v)
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"nx": x, "ny": y, "nz": z, "mode": mode, "values": values})
}
func savedMRCWrite(ctx context.Context, in al.Inputs) (any, error) {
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
	mode, mok := m["mode"].(int64)
	values, vok := m["values"].([]any)
	n, width, ok := savedMRCShape(x, y, z, mode)
	if !xok || !yok || !zok || !mok || !vok || !ok || int64(len(values)) != n {
		return nil, bad
	}
	b := make([]byte, 1024+n*int64(width))
	le := binary.LittleEndian
	for i, v := range map[int]int64{0: x, 4: y, 8: z, 12: mode, 28: x, 32: y, 36: z, 64: 1, 68: 2, 72: 3, 88: 1, 108: 20140} {
		le.PutUint32(b[i:], uint32(v))
	}
	for i, v := range map[int]float32{40: float32(x), 44: float32(y), 48: float32(z), 52: 90, 56: 90, 60: 90, 76: 1, 80: 0, 84: -1, 216: -1} {
		le.PutUint32(b[i:], math.Float32bits(v))
	}
	copy(b[208:], "MAP DA\x00\x00")
	for i, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok {
			return nil, bad
		}
		at := 1024 + i*width
		switch mode {
		case 0:
			if v < -128 || v > 127 {
				return nil, bad
			}
			b[at] = byte(v)
		case 1:
			if v < -32768 || v > 32767 {
				return nil, bad
			}
			le.PutUint16(b[at:], uint16(v))
		case 6:
			if v < 0 || v > 65535 {
				return nil, bad
			}
			le.PutUint16(b[at:], uint16(v))
		}
	}
	return savedLegacyWriterEncoded(ctx, b)
}
