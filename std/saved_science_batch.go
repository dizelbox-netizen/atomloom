package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"strconv"
	"strings"
)

const savedScienceCap = 256 << 10

func registerSavedScienceBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_protobuf_wire", al.Ports{"fields": al.Records}, al.String, savedProtoEncode},
		{"file.encode_wkb_geometry", al.Ports{"geometry": al.Object}, al.String, savedWKBEncode},
		{"file.encode_nrrd_integer_tensor", al.Ports{"kind": al.String, "shape": al.Array, "values": al.Array, "endian": al.String}, al.String, savedNRRDEncode},
		{"image.decode_xpm2_rgba", al.Ports{"text": al.String}, al.Object, savedXPM2},
		{"image.decode_farbfeld_rgba16", al.Ports{"data": al.String}, al.Object, savedFarbfeld},
		{"file.decode_vtk_legacy_mesh", al.Ports{"text": al.String}, al.Object, savedVTKMesh},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedScienceBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedScienceCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedScienceCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedScienceOutput(ctx context.Context, v any) (any, error) {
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
func savedProtoEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["fields"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0)
	invalid := al.Reject(al.Invalid)
	appendVar := func(n uint64) { out = binary.AppendUvarint(out, n) }
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, invalid
		}
		field, fok := r["field"].(int64)
		kind, kok := r["kind"].(string)
		value, vok := r["value"].(string)
		if !fok || !kok || !vok || field < 1 || field > 536870911 {
			return nil, invalid
		}
		if kind == "bytes" {
			b, e := savedScienceBytes(value)
			if e != nil {
				return nil, e
			}
			if len(b) > savedScienceCap-len(out) {
				return nil, al.Reject(al.Limit)
			}
			appendVar(uint64(field)<<3 | 2)
			appendVar(uint64(len(b)))
			out = append(out, b...)
		} else {
			n, e := strconv.ParseUint(value, 10, 64)
			if e != nil || strconv.FormatUint(n, 10) != value {
				return nil, invalid
			}
			switch kind {
			case "varint":
				appendVar(uint64(field) << 3)
				appendVar(n)
			case "fixed64":
				appendVar(uint64(field)<<3 | 1)
				out = binary.LittleEndian.AppendUint64(out, n)
			case "fixed32":
				if n > math.MaxUint32 {
					return nil, invalid
				}
				appendVar(uint64(field)<<3 | 5)
				out = binary.LittleEndian.AppendUint32(out, uint32(n))
			default:
				return nil, invalid
			}
		}
		if len(out) > savedScienceCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedScienceOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedWKBEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	g, ok := in["geometry"].(al.Inputs)
	if len(in) != 1 || !ok || len(g) != 2 {
		return nil, invalid
	}
	kind, kok := g["type"].(string)
	coord, cok := g["coordinates"].([]any)
	if !kok || !cok {
		return nil, invalid
	}
	out := []byte{1}
	var points int
	point := func(raw any) ([2]float64, error) {
		var nums [2]float64
		if ctx.Err() != nil {
			return nums, al.Reject(al.Canceled)
		}
		if points >= 4096 {
			return nums, al.Reject(al.Limit)
		}
		p, ok := raw.([]any)
		if !ok || len(p) != 2 {
			return nums, invalid
		}
		for i, v := range p {
			r, ok := v.(al.Inputs)
			if !ok || len(r) != 3 {
				return nums, invalid
			}
			h, hok := r["bits_hex"].(string)
			n, nok := r["numerator"].(string)
			d, dok := r["denominator"].(string)
			if !hok || !nok || !dok || len(h) != 16 || strings.ToLower(h) != h {
				return nums, invalid
			}
			b, e := hex.DecodeString(h)
			if e != nil {
				return nums, invalid
			}
			bits := binary.BigEndian.Uint64(b)
			f := math.Float64frombits(bits)
			ratio := new(big.Rat).SetFloat64(f)
			if ratio == nil || ratio.Num().String() != n || ratio.Denom().String() != d {
				return nums, invalid
			}
			nums[i] = f
			out = binary.LittleEndian.AppendUint64(out, bits)
		}
		points++
		return nums, nil
	}
	switch kind {
	case "Point":
		out = binary.LittleEndian.AppendUint32(out, 1)
		if _, e := point(coord); e != nil {
			return nil, e
		}
	case "LineString":
		if len(coord) < 2 {
			return nil, invalid
		}
		if len(coord) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		out = binary.LittleEndian.AppendUint32(out, 2)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(coord)))
		for _, p := range coord {
			if _, e := point(p); e != nil {
				return nil, e
			}
		}
	case "Polygon":
		if len(coord) < 1 || len(coord) > 256 {
			return nil, invalid
		}
		out = binary.LittleEndian.AppendUint32(out, 3)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(coord)))
		for _, raw := range coord {
			ring, ok := raw.([]any)
			if !ok || len(ring) < 4 {
				return nil, invalid
			}
			if len(ring) > 4096-points {
				return nil, al.Reject(al.Limit)
			}
			out = binary.LittleEndian.AppendUint32(out, uint32(len(ring)))
			var first, last [2]float64
			for i, p := range ring {
				v, e := point(p)
				if e != nil {
					return nil, e
				}
				if i == 0 {
					first = v
				}
				last = v
			}
			if first != last {
				return nil, invalid
			}
		}
	default:
		return nil, invalid
	}
	return savedScienceOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedNRRDEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	invalid := al.Reject(al.Invalid)
	kind, kok := in["kind"].(string)
	endian, eok := in["endian"].(string)
	shape, sok := in["shape"].([]any)
	values, vok := in["values"].([]any)
	if len(in) != 4 || !kok || !eok || !sok || !vok || len(shape) < 1 || len(shape) > 4 {
		return nil, invalid
	}
	width := 0
	signed := false
	switch kind {
	case "uint8":
		width = 1
	case "int8":
		width = 1
		signed = true
	case "uint16":
		width = 2
	case "int16":
		width = 2
		signed = true
	case "uint32":
		width = 4
	case "int32":
		width = 4
		signed = true
	case "int64":
		width = 8
		signed = true
	default:
		return nil, invalid
	}
	var order binary.ByteOrder = binary.LittleEndian
	if width == 1 {
		if endian != "none" {
			return nil, invalid
		}
	} else if endian == "big" {
		order = binary.BigEndian
	} else if endian != "little" {
		return nil, invalid
	}
	count := int64(1)
	dims := make([]string, len(shape))
	for i, v := range shape {
		n, ok := v.(int64)
		if !ok || n < 1 {
			return nil, invalid
		}
		if n > 65536/count {
			return nil, al.Reject(al.Limit)
		}
		count *= n
		dims[i] = strconv.FormatInt(n, 10)
	}
	if int64(len(values)) != count {
		return nil, invalid
	}
	header := "NRRD0005\ntype: " + kind + "\ndimension: " + strconv.Itoa(len(shape)) + "\nsizes: " + strings.Join(dims, " ") + "\nencoding: raw\n"
	if width > 1 {
		header += "endian: " + endian + "\n"
	}
	header += "\n"
	if count*int64(width)+int64(len(header)) > savedScienceCap {
		return nil, al.Reject(al.Limit)
	}
	out := []byte(header)
	for _, raw := range values {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok {
			return nil, invalid
		}
		if signed && width < 8 {
			n := int64(1) << uint(width*8-1)
			if v < -n || v >= n {
				return nil, invalid
			}
		} else if !signed {
			if v < 0 || uint64(v) > (uint64(1)<<uint(width*8))-1 {
				return nil, invalid
			}
		}
		switch width {
		case 1:
			out = append(out, byte(v))
		case 2:
			var word [2]byte
			order.PutUint16(word[:], uint16(v))
			out = append(out, word[:]...)
		case 4:
			var word [4]byte
			order.PutUint32(word[:], uint32(v))
			out = append(out, word[:]...)
		case 8:
			var word [8]byte
			order.PutUint64(word[:], uint64(v))
			out = append(out, word[:]...)
		}
	}
	return savedScienceOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedXPM2(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedScienceCap {
		return nil, al.Reject(al.Limit)
	}
	invalid := al.Reject(al.Invalid)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return nil, invalid
	}
	for _, c := range []byte(s) {
		if c != '\n' && (c < 32 || c > 126) {
			return nil, invalid
		}
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 2 || lines[0] != "! XPM2" {
		return nil, invalid
	}
	p := strings.Fields(lines[1])
	if len(p) != 4 {
		return nil, invalid
	}
	var a [4]int
	for i, x := range p {
		n, e := strconv.Atoi(x)
		if e != nil || n < 1 || strconv.Itoa(n) != x {
			return nil, invalid
		}
		a[i] = n
	}
	w, h, colors, cpp := a[0], a[1], a[2], a[3]
	if w > 65536/h || colors > 256 || cpp > 4 {
		return nil, al.Reject(al.Limit)
	}
	if len(lines) != 2+colors+h {
		return nil, invalid
	}
	palette := map[string][4]byte{}
	for _, l := range lines[2 : 2+colors] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(l) <= cpp || l[cpp] != ' ' {
			return nil, invalid
		}
		key := l[:cpp]
		if _, ok := palette[key]; ok {
			return nil, invalid
		}
		p := strings.Fields(l[cpp:])
		if len(p) != 2 || p[0] != "c" {
			return nil, invalid
		}
		var rgba [4]byte
		if p[1] != "None" {
			if len(p[1]) != 7 || p[1][0] != '#' {
				return nil, invalid
			}
			b, e := hex.DecodeString(p[1][1:])
			if e != nil {
				return nil, invalid
			}
			copy(rgba[:3], b)
			rgba[3] = 255
		}
		palette[key] = rgba
	}
	out := make([]byte, 0, w*h*4)
	for _, l := range lines[2+colors:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(l) != w*cpp {
			return nil, invalid
		}
		for i := 0; i < len(l); i += cpp {
			v, ok := palette[l[i:i+cpp]]
			if !ok {
				return nil, invalid
			}
			out = append(out, v[:]...)
		}
	}
	return savedScienceOutput(ctx, al.Inputs{"width": int64(w), "height": int64(h), "rgba_base64": base64.StdEncoding.EncodeToString(out)})
}
func savedFarbfeld(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedScienceBytes(in["data"])
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(b) < 16 || string(b[:8]) != "farbfeld" {
		return nil, invalid
	}
	w, h := int64(binary.BigEndian.Uint32(b[8:12])), int64(binary.BigEndian.Uint32(b[12:16]))
	if w < 1 || h < 1 {
		return nil, invalid
	}
	if w > 16384/h {
		return nil, al.Reject(al.Limit)
	}
	if w*h*8 != int64(len(b)-16) {
		return nil, invalid
	}
	out := make([]any, 0, int(w*h*4))
	for i := 16; i < len(b); i += 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out = append(out, int64(binary.BigEndian.Uint16(b[i:i+2])))
	}
	return savedScienceOutput(ctx, al.Inputs{"width": w, "height": h, "rgba16": out})
}
func savedVTKMesh(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedGeometryLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(lines) < 6 || lines[0] != "# vtk DataFile Version 3.0" || lines[2] != "ASCII" || lines[3] != "DATASET POLYDATA" {
		return nil, invalid
	}
	tokens := strings.Fields(strings.Join(lines[4:], "\n"))
	at := 0
	take := func() (string, bool) {
		if at >= len(tokens) {
			return "", false
		}
		s := tokens[at]
		at++
		return s, true
	}
	if x, _ := take(); x != "POINTS" {
		return nil, invalid
	}
	ntext, _ := take()
	n, e := savedGeometryIndex(ntext)
	if e != nil || n < 0 {
		return nil, invalid
	}
	if n > 4096 {
		return nil, al.Reject(al.Limit)
	}
	kind, _ := take()
	if kind != "float" && kind != "double" {
		return nil, invalid
	}
	vertices := make([]any, 0, int(n))
	for i := int64(0); i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(tokens)-at < 3 {
			return nil, invalid
		}
		v, e := savedGeometryVertex(tokens[at : at+3])
		if e != nil {
			return nil, e
		}
		vertices = append(vertices, v)
		at += 3
	}
	if x, _ := take(); x != "POLYGONS" {
		return nil, invalid
	}
	s, _ := take()
	nf, e := savedGeometryIndex(s)
	if e != nil || nf < 0 {
		return nil, invalid
	}
	if nf > 1024 {
		return nil, al.Reject(al.Limit)
	}
	s, _ = take()
	cells, e := savedGeometryIndex(s)
	if e != nil || cells < 0 || cells != int64(len(tokens)-at) {
		return nil, invalid
	}
	faces := make([]any, 0, int(nf))
	indices := 0
	for i := int64(0); i < nf; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, _ := take()
		count, e := savedGeometryIndex(s)
		if e != nil || count < 3 || count > int64(len(tokens)-at) {
			return nil, invalid
		}
		if count > 64 || indices+int(count) > 16384 {
			return nil, al.Reject(al.Limit)
		}
		f := make([]any, 0, int(count))
		for j := int64(0); j < count; j++ {
			x, _ := take()
			v, e := savedGeometryIndex(x)
			if e != nil || v < 0 || v >= n {
				return nil, invalid
			}
			f = append(f, v)
		}
		indices += int(count)
		faces = append(faces, f)
	}
	if at != len(tokens) {
		return nil, invalid
	}
	return savedScienceOutput(ctx, al.Inputs{"vertices": vertices, "faces": faces})
}
