package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"strconv"
	"strings"
)

func registerSavedGeometryWriters(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind       al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_obj_mesh", "mesh", al.Object, savedOBJWrite},
		{"file.encode_ply_ascii_mesh", "mesh", al.Object, savedPLYWrite},
		{"file.encode_vtk_legacy_mesh", "mesh", al.Object, savedVTKWrite},
		{"image.encode_pfm_samples", "image", al.Object, savedPFMWrite},
		{"file.encode_nmea_sentences", "records", al.Records, savedNMEAWrite},
		{"file.encode_intel_hex_segments", "document", al.Object, savedIntelWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: al.String, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedGeometryWriterRat(raw any) (*big.Rat, bool) {
	r, ok := raw.(al.Inputs)
	if !ok || len(r) != 2 {
		return nil, false
	}
	n, nok := r["numerator"].(string)
	d, dok := r["denominator"].(string)
	if !nok || !dok || len(n) > 384 || len(d) > 384 {
		return nil, false
	}
	p, pok := new(big.Int).SetString(n, 10)
	q, qok := new(big.Int).SetString(d, 10)
	if !pok || !qok || q.Sign() <= 0 || p.String() != n || q.String() != d {
		return nil, false
	}
	rat := new(big.Rat).SetFrac(p, q)
	return rat, rat.Num().String() == n && rat.Denom().String() == d
}
func savedGeometryWriterDecimal(r *big.Rat) (string, bool) {
	d := new(big.Int).Set(r.Denom())
	two, five := big.NewInt(2), big.NewInt(5)
	a, b := 0, 0
	rem := new(big.Int)
	for {
		rem.Mod(d, two)
		if rem.Sign() != 0 {
			break
		}
		d.Quo(d, two)
		a++
		if a > 256 {
			return "", false
		}
	}
	for {
		rem.Mod(d, five)
		if rem.Sign() != 0 {
			break
		}
		d.Quo(d, five)
		b++
		if b > 256 {
			return "", false
		}
	}
	if d.Cmp(big.NewInt(1)) != 0 {
		return "", false
	}
	digits := a
	if b > digits {
		digits = b
	}
	s := r.FloatString(digits)
	if strings.ContainsRune(s, '.') {
		s = strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
	}
	if len(s) > 128 {
		return "", false
	}
	v, e := savedDecimalCoordinate(s)
	if e != nil {
		return "", false
	}
	m := v.(al.Inputs)
	return s, m["numerator"] == r.Num().String() && m["denominator"] == r.Denom().String()
}
func savedGeometryWriterText(ctx context.Context, s string) (any, error) {
	if len(s) > savedFormatsCap {
		return nil, al.Reject(al.Limit)
	}
	return savedFormatsOutput(ctx, s)
}
func savedOBJWrite(ctx context.Context, in al.Inputs) (any, error) {
	return savedMeshWrite(ctx, in, "obj")
}
func savedPLYWrite(ctx context.Context, in al.Inputs) (any, error) {
	return savedMeshWrite(ctx, in, "ply")
}
func savedVTKWrite(ctx context.Context, in al.Inputs) (any, error) {
	return savedMeshWrite(ctx, in, "vtk")
}
func savedMeshWrite(ctx context.Context, in al.Inputs, kind string) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	m, ok := in["mesh"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	vertices, vok := m["vertices"].([]any)
	faces, fok := m["faces"].([]any)
	if !vok || !fok {
		return nil, bad
	}
	if len(vertices) > 4096 || len(faces) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	var points, polys strings.Builder
	indices := 0
	for _, raw := range vertices {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := raw.([]any)
		if !ok || len(p) != 3 {
			return nil, bad
		}
		parts := []string{}
		for _, raw := range p {
			r, ok := savedGeometryWriterRat(raw)
			if !ok {
				return nil, bad
			}
			v, ok := savedGeometryWriterDecimal(r)
			if !ok {
				return nil, bad
			}
			parts = append(parts, v)
		}
		if kind == "obj" {
			points.WriteString("v ")
		}
		points.WriteString(strings.Join(parts, " ") + "\n")
		if points.Len() > savedFormatsCap {
			return nil, al.Reject(al.Limit)
		}
	}
	for _, raw := range faces {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f, ok := raw.([]any)
		if !ok || len(f) < 3 {
			return nil, bad
		}
		if len(f) > 64 || indices+len(f) > 16384 {
			return nil, al.Reject(al.Limit)
		}
		indices += len(f)
		parts := []string{}
		for _, raw := range f {
			v, ok := raw.(int64)
			if !ok || v < 0 || v >= int64(len(vertices)) {
				return nil, bad
			}
			if kind == "obj" {
				v++
			}
			parts = append(parts, strconv.FormatInt(v, 10))
		}
		if kind == "obj" {
			polys.WriteString("f ")
		} else {
			fmt.Fprintf(&polys, "%d ", len(f))
		}
		polys.WriteString(strings.Join(parts, " ") + "\n")
		if polys.Len()+points.Len() > savedFormatsCap {
			return nil, al.Reject(al.Limit)
		}
	}
	var out strings.Builder
	switch kind {
	case "obj":
		out.WriteString(points.String())
		out.WriteString(polys.String())
	case "ply":
		fmt.Fprintf(&out, "ply\nformat ascii 1.0\nelement vertex %d\nproperty double x\nproperty double y\nproperty double z\nelement face %d\nproperty list uchar int vertex_indices\nend_header\n", len(vertices), len(faces))
		out.WriteString(points.String())
		out.WriteString(polys.String())
	case "vtk":
		fmt.Fprintf(&out, "# vtk DataFile Version 3.0\nAtomLoom saved mesh\nASCII\nDATASET POLYDATA\nPOINTS %d double\n", len(vertices))
		out.WriteString(points.String())
		fmt.Fprintf(&out, "POLYGONS %d %d\n", len(faces), indices+len(faces))
		out.WriteString(polys.String())
	default:
		return nil, bad
	}
	return savedGeometryWriterText(ctx, out.String())
}
func savedPFMWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	m, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 6 {
		return nil, bad
	}
	w, wok := m["width"].(int64)
	h, hok := m["height"].(int64)
	ch, cok := m["channels"].(int64)
	endian, eok := m["endian"].(string)
	samples, sok := m["samples"].([]any)
	scale, scaleok := savedGeometryWriterRat(m["scale"])
	if !wok || !hok || !cok || !eok || !sok || !scaleok || w < 1 || h < 1 || (ch != 1 && ch != 3) || scale.Sign() <= 0 {
		return nil, bad
	}
	if w > 4096/h || w*h > 4096/ch {
		return nil, al.Reject(al.Limit)
	}
	if int64(len(samples)) != w*h*ch {
		return nil, bad
	}
	scaleText, ok := savedGeometryWriterDecimal(scale)
	if !ok {
		return nil, bad
	}
	var order binary.ByteOrder
	switch endian {
	case "big":
		order = binary.BigEndian
	case "little":
		order = binary.LittleEndian
		scaleText = "-" + scaleText
	default:
		return nil, bad
	}
	if len(scaleText) > 128 {
		return nil, bad
	}
	magic := "Pf"
	if ch == 3 {
		magic = "PF"
	}
	out := []byte(fmt.Sprintf("%s\n%d %d\n%s\n", magic, w, h, scaleText))
	stride := w * ch
	for y := h - 1; y >= 0; y-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := int64(0); x < stride; x++ {
			r, ok := samples[y*stride+x].(al.Inputs)
			if !ok || len(r) != 3 {
				return nil, bad
			}
			s, sok := r["bits_hex"].(string)
			if !sok || len(s) != 8 {
				return nil, bad
			}
			b, e := hex.DecodeString(s)
			if e != nil || hex.EncodeToString(b) != s {
				return nil, bad
			}
			bits := binary.BigEndian.Uint32(b)
			v := new(big.Rat).SetFloat64(float64(math.Float32frombits(bits)))
			if v == nil {
				return nil, bad
			}
			v.Mul(v, scale)
			if r["numerator"] != v.Num().String() || r["denominator"] != v.Denom().String() {
				return nil, bad
			}
			var wire [4]byte
			order.PutUint32(wire[:], bits)
			out = append(out, wire[:]...)
		}
	}
	if len(out) > savedFormatsCap {
		return nil, al.Reject(al.Limit)
	}
	return savedFormatsOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedGeometryWriterASCII(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) > savedFormatsCap {
		return "", false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return "", false
		}
	}
	return s, true
}
func savedNMEAWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 || len(rows) == 0 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, bad
		}
		ord, ook := r["ordinal"].(int64)
		talker, tok := r["talker"].(string)
		sentence, sok := r["sentence"].(string)
		fields, fok := r["fields"].([]any)
		if !ook || !tok || !sok || !fok || ord != int64(i) || !savedEDIIdentifier(talker, 2, 2) || !savedEDIIdentifier(sentence, 3, 3) {
			return nil, bad
		}
		body := talker + sentence
		for _, raw := range fields {
			s, ok := savedGeometryWriterASCII(raw)
			if !ok || strings.ContainsAny(s, ",!*$") {
				return nil, bad
			}
			body += "," + s
			if len(body) > 76 {
				return nil, bad
			}
		}
		var sum byte
		for _, c := range []byte(body) {
			sum ^= c
		}
		fmt.Fprintf(&out, "$%s*%02X\n", body, sum)
		if out.Len() > savedFormatsCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedGeometryWriterText(ctx, out.String())
}
func savedIntelWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 2 {
		return nil, bad
	}
	segments, sok := d["segments"].([]any)
	entry, p := d["entry"]
	if !sok || !p {
		return nil, bad
	}
	if len(segments) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	lines, total := 0, 0
	emit := func(kind byte, address uint16, data []byte) error {
		r := []byte{byte(len(data)), byte(address >> 8), byte(address), kind}
		r = append(r, data...)
		var sum byte
		for _, c := range r {
			sum += c
		}
		r = append(r, 0-sum)
		out.WriteString(":" + strings.ToUpper(hex.EncodeToString(r)) + "\n")
		lines++
		if lines > 8192 || out.Len() > savedFormatsCap {
			return al.Reject(al.Limit)
		}
		return nil
	}
	previous := int64(-1)
	base := uint64(0)
	for _, raw := range segments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		address, aok := r["address"].(int64)
		n, nok := r["bytes"].(int64)
		s, sok := r["data_base64"].(string)
		if !aok || !nok || !sok || address < 0 || address > math.MaxUint32 || n < 1 || n > 65536 || n > int64(math.MaxUint32)+1-address || address <= previous || len(s) > base64.StdEncoding.EncodedLen(65536) {
			return nil, bad
		}
		b, e := base64.StdEncoding.Strict().DecodeString(s)
		if e != nil || base64.StdEncoding.EncodeToString(b) != s || int64(len(b)) != n {
			return nil, bad
		}
		total += len(b)
		if total > 65536 {
			return nil, al.Reject(al.Limit)
		}
		previous = address + n
		a := uint64(address)
		for len(b) > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			high := a >> 16
			if high != base {
				if e := emit(4, 0, []byte{byte(high >> 8), byte(high)}); e != nil {
					return nil, e
				}
				base = high
			}
			low := a & 0xffff
			take := len(b)
			if take > 64 {
				take = 64
			}
			if uint64(take) > 65536-low {
				take = int(65536 - low)
			}
			if e := emit(0, uint16(low), b[:take]); e != nil {
				return nil, e
			}
			a += uint64(take)
			b = b[take:]
		}
	}
	if entry != nil {
		r, ok := entry.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		kind, kok := r["kind"].(string)
		address, aok := r["address"].(int64)
		if !kok || !aok || address < 0 || address > math.MaxUint32 {
			return nil, bad
		}
		var data []byte
		typ := byte(5)
		switch kind {
		case "linear":
			data = binary.BigEndian.AppendUint32(nil, uint32(address))
		case "segment":
			if address > 0x10ffef {
				return nil, bad
			}
			cs := address >> 4
			if cs > 65535 {
				cs = 65535
			}
			ip := address - cs*16
			data = binary.BigEndian.AppendUint16(nil, uint16(cs))
			data = binary.BigEndian.AppendUint16(data, uint16(ip))
			typ = 3
		default:
			return nil, bad
		}
		if e := emit(typ, 0, data); e != nil {
			return nil, e
		}
	}
	if e := emit(1, 0, nil); e != nil {
		return nil, e
	}
	return savedGeometryWriterText(ctx, out.String())
}
