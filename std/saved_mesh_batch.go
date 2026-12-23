package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedMeshCap = 256 << 10
const savedMeshPixels = 65536

func registerSavedMeshBatch(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"image.encode_bmp_rgb24", al.Ports{"rgb_base64": al.String, "width": al.Int, "height": al.Int}, al.String, savedBMPEncode},
		{"image.encode_tga_rgba", al.Ports{"rgba_base64": al.String, "width": al.Int, "height": al.Int}, al.String, savedTGAEncode},
		{"file.encode_bencode_value", al.Ports{"document": al.Object}, al.String, savedBencodeEncode},
		{"file.encode_messagepack_value", al.Ports{"document": al.Object}, al.String, savedMessagePackEncode},
		{"file.decode_obj_mesh", al.Ports{"text": al.String}, al.Object, savedOBJMesh},
		{"file.decode_ply_ascii_mesh", al.Ports{"text": al.String}, al.Object, savedPLYMesh},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedMeshBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedMeshCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedMeshCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedMeshOutput(ctx context.Context, v any) (any, error) {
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
func savedPixels(ctx context.Context, in al.Inputs, port string, components int64) (int, int, []byte, error) {
	if ctx.Err() != nil {
		return 0, 0, nil, al.Reject(al.Canceled)
	}
	w, wok := in["width"].(int64)
	h, hok := in["height"].(int64)
	if len(in) != 3 || !wok || !hok || w < 1 || h < 1 {
		return 0, 0, nil, al.Reject(al.Invalid)
	}
	if w > savedMeshPixels/h {
		return 0, 0, nil, al.Reject(al.Limit)
	}
	raw, e := savedMeshBytes(in[port])
	if e != nil {
		return 0, 0, nil, e
	}
	if int64(len(raw)) != w*h*components {
		return 0, 0, nil, al.Reject(al.Invalid)
	}
	return int(w), int(h), raw, nil
}
func savedBMPEncode(ctx context.Context, in al.Inputs) (any, error) {
	w, h, raw, e := savedPixels(ctx, in, "rgb_base64", 3)
	if e != nil {
		return nil, e
	}
	stride := (3*w + 3) &^ 3
	size := stride * h
	if size+54 > savedMeshCap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 54+size)
	le := binary.LittleEndian
	copy(out, "BM")
	le.PutUint32(out[2:6], uint32(len(out)))
	le.PutUint32(out[10:14], 54)
	le.PutUint32(out[14:18], 40)
	le.PutUint32(out[18:22], uint32(w))
	le.PutUint32(out[22:26], uint32(h))
	le.PutUint16(out[26:28], 1)
	le.PutUint16(out[28:30], 24)
	le.PutUint32(out[34:38], uint32(size))
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < w; x++ {
			s := (y*w + x) * 3
			d := 54 + (h-1-y)*stride + x*3
			out[d], out[d+1], out[d+2] = raw[s+2], raw[s+1], raw[s]
		}
	}
	return savedMeshOutput(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedTGAEncode(ctx context.Context, in al.Inputs) (any, error) {
	w, h, raw, e := savedPixels(ctx, in, "rgba_base64", 4)
	if e != nil {
		return nil, e
	}
	if w > 65535 || h > 65535 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]byte, 18)
	out[2] = 10
	binary.LittleEndian.PutUint16(out[12:14], uint16(w))
	binary.LittleEndian.PutUint16(out[14:16], uint16(h))
	out[16] = 32
	out[17] = 0x28
	count := w * h
	equal := func(i, j int) bool { return bytes.Equal(raw[4*i:4*i+4], raw[4*j:4*j+4]) }
	emit := func(i int) { p := 4 * i; out = append(out, raw[p+2], raw[p+1], raw[p], raw[p+3]) }
	for i := 0; i < count; {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// End packets at row boundaries as well as the format's 128-pixel cap.
		limit := min(128, w-i%w)
		run := 1
		for run < limit && equal(i, i+run) {
			run++
		}
		if run >= 2 {
			out = append(out, 0x80|byte(run-1))
			emit(i)
			i += run
		} else {
			n := 1
			for n < limit {
				if n+1 < limit && equal(i+n, i+n+1) {
					break
				}
				n++
			}
			out = append(out, byte(n-1))
			for j := 0; j < n; j++ {
				emit(i + j)
			}
			i += n
		}
		if len(out) > savedMeshCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedMeshOutput(ctx, base64.StdEncoding.EncodeToString(out))
}

type savedMeshWriter struct {
	ctx   context.Context
	out   []byte
	nodes int
}

func (w *savedMeshWriter) node(d int) error {
	if w.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	w.nodes++
	if d > 32 || w.nodes > 4096 {
		return al.Reject(al.Limit)
	}
	return nil
}
func (w *savedMeshWriter) append(v []byte) error {
	if len(v) > savedMeshCap-len(w.out) {
		return al.Reject(al.Limit)
	}
	w.out = append(w.out, v...)
	return nil
}
func (w *savedMeshWriter) bstring(v []byte) error {
	if e := w.append([]byte(strconv.Itoa(len(v)) + ":")); e != nil {
		return e
	}
	return w.append(v)
}
func (w *savedMeshWriter) bencode(v any, d int) error {
	if e := w.node(d); e != nil {
		return e
	}
	invalid := al.Reject(al.Invalid)
	switch x := v.(type) {
	case int64:
		return w.append([]byte("i" + strconv.FormatInt(x, 10) + "e"))
	case []any:
		if len(x) > 4096 {
			return al.Reject(al.Limit)
		}
		if e := w.append([]byte{'l'}); e != nil {
			return e
		}
		for _, v := range x {
			if e := w.bencode(v, d+1); e != nil {
				return e
			}
		}
		return w.append([]byte{'e'})
	case al.Inputs:
		if len(x) != 1 {
			return invalid
		}
		if raw, ok := x["bytes_base64"]; ok {
			b, e := savedMeshBytes(raw)
			if e != nil {
				return e
			}
			return w.bstring(b)
		}
		rows, ok := x["dictionary"].([]any)
		if !ok {
			return invalid
		}
		if len(rows) > 2048 {
			return al.Reject(al.Limit)
		}
		type pair struct {
			k []byte
			v any
		}
		pairs := make([]pair, 0, len(rows))
		seen := map[string]bool{}
		keyBytes := 0
		for _, raw := range rows {
			if w.ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 2 {
				return invalid
			}
			k, e := savedMeshBytes(r["key_base64"])
			if e != nil {
				return e
			}
			v, ok := r["value"]
			if !ok || seen[string(k)] {
				return invalid
			}
			seen[string(k)] = true
			keyBytes += len(k)
			if keyBytes > savedMeshCap {
				return al.Reject(al.Limit)
			}
			pairs = append(pairs, pair{k, v})
		}
		sort.Slice(pairs, func(i, j int) bool { return bytes.Compare(pairs[i].k, pairs[j].k) < 0 })
		if e := w.append([]byte{'d'}); e != nil {
			return e
		}
		for _, p := range pairs {
			if e := w.node(d + 1); e != nil {
				return e
			}
			if e := w.bstring(p.k); e != nil {
				return e
			}
			if e := w.bencode(p.v, d+1); e != nil {
				return e
			}
		}
		return w.append([]byte{'e'})
	default:
		return invalid
	}
}
func (w *savedMeshWriter) mpnum(code byte, u uint64, n int) error {
	var b [9]byte
	b[0] = code
	binary.BigEndian.PutUint64(b[1:], u)
	r := []byte{code}
	r = append(r, b[9-n:]...)
	return w.append(r)
}
func (w *savedMeshWriter) mpLen(n int, fix, code8, code16, code32 byte, fixCap int) error {
	if fixCap > 0 && n < fixCap {
		return w.append([]byte{fix | byte(n)})
	}
	if code8 != 0 && n <= 255 {
		return w.mpnum(code8, uint64(n), 1)
	}
	if n <= 65535 {
		return w.mpnum(code16, uint64(n), 2)
	}
	return w.mpnum(code32, uint64(n), 4)
}
func (w *savedMeshWriter) msgpack(v any, d int) error {
	if e := w.node(d); e != nil {
		return e
	}
	invalid := al.Reject(al.Invalid)
	switch x := v.(type) {
	case nil:
		return w.append([]byte{0xc0})
	case bool:
		if x {
			return w.append([]byte{0xc3})
		}
		return w.append([]byte{0xc2})
	case int64:
		switch {
		case x >= 0 && x <= 127:
			return w.append([]byte{byte(x)})
		case x >= -32 && x < 0:
			return w.append([]byte{byte(x)})
		case x >= 0 && x <= math.MaxUint8:
			return w.mpnum(0xcc, uint64(x), 1)
		case x >= 0 && x <= math.MaxUint16:
			return w.mpnum(0xcd, uint64(x), 2)
		case x >= 0 && x <= math.MaxUint32:
			return w.mpnum(0xce, uint64(x), 4)
		case x >= 0:
			return w.mpnum(0xcf, uint64(x), 8)
		case x >= math.MinInt8:
			return w.mpnum(0xd0, uint64(x), 1)
		case x >= math.MinInt16:
			return w.mpnum(0xd1, uint64(x), 2)
		case x >= math.MinInt32:
			return w.mpnum(0xd2, uint64(x), 4)
		default:
			return w.mpnum(0xd3, uint64(x), 8)
		}
	case string:
		if !utf8.ValidString(x) {
			return invalid
		}
		if len(x) > savedMeshCap {
			return al.Reject(al.Limit)
		}
		if e := w.mpLen(len(x), 0xa0, 0xd9, 0xda, 0xdb, 32); e != nil {
			return e
		}
		return w.append([]byte(x))
	case []any:
		if len(x) > 4096 {
			return al.Reject(al.Limit)
		}
		if e := w.mpLen(len(x), 0x90, 0, 0xdc, 0xdd, 16); e != nil {
			return e
		}
		for _, v := range x {
			if e := w.msgpack(v, d+1); e != nil {
				return e
			}
		}
		return nil
	case al.Inputs:
		if len(x) != 1 {
			return invalid
		}
		if raw, ok := x["bytes_base64"]; ok {
			v, e := savedMeshBytes(raw)
			if e != nil {
				return e
			}
			if e := w.mpLen(len(v), 0, 0xc4, 0xc5, 0xc6, 0); e != nil {
				return e
			}
			return w.append(v)
		}
		rows, ok := x["map"].([]any)
		if !ok {
			return invalid
		}
		if len(rows) > 2048 {
			return al.Reject(al.Limit)
		}
		if e := w.mpLen(len(rows), 0x80, 0, 0xde, 0xdf, 16); e != nil {
			return e
		}
		seen := map[string]bool{}
		for _, raw := range rows {
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 2 {
				return invalid
			}
			k, kok := r["key"].(string)
			v, vok := r["value"]
			if !kok || !vok || seen[k] {
				return invalid
			}
			seen[k] = true
			if e := w.msgpack(k, d+1); e != nil {
				return e
			}
			if e := w.msgpack(v, d+1); e != nil {
				return e
			}
		}
		return nil
	default:
		return invalid
	}
}
func savedMeshEncode(ctx context.Context, in al.Inputs, bencode bool) (any, error) {
	doc, ok := in["document"].(al.Inputs)
	if len(in) != 1 || !ok || len(doc) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	v, ok := doc["value"]
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	w := savedMeshWriter{ctx: ctx}
	var e error
	if bencode {
		e = w.bencode(v, 0)
	} else {
		e = w.msgpack(v, 0)
	}
	if e != nil {
		return nil, e
	}
	return savedMeshOutput(ctx, base64.StdEncoding.EncodeToString(w.out))
}
func savedBencodeEncode(ctx context.Context, in al.Inputs) (any, error) {
	return savedMeshEncode(ctx, in, true)
}
func savedMessagePackEncode(ctx context.Context, in al.Inputs) (any, error) {
	return savedMeshEncode(ctx, in, false)
}

var savedDecimalPattern = regexp.MustCompile("^[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE]([+-]?[0-9]+))?$")

func savedDecimalCoordinate(s string) (any, error) {
	if len(s) > 128 {
		return nil, al.Reject(al.Limit)
	}
	m := savedDecimalPattern.FindStringSubmatch(s)
	if len(m) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if m[1] != "" {
		n, e := strconv.ParseInt(m[1], 10, 32)
		if e != nil || n < -64 || n > 64 {
			return nil, al.Reject(al.Invalid)
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}, nil
}
func savedGeometryLines(ctx context.Context, in al.Inputs) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedMeshCap {
		return nil, al.Reject(al.Limit)
	}
	for _, c := range []byte(s) {
		if c != '\t' && c != '\n' && c != '\r' && (c < 32 || c > 126) {
			return nil, al.Reject(al.Invalid)
		}
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return nil, al.Reject(al.Invalid)
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), nil
}
func savedGeometryVertex(parts []string) (any, error) {
	if len(parts) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 3)
	for i, s := range parts {
		v, e := savedDecimalCoordinate(s)
		if e != nil {
			return nil, e
		}
		out[i] = v
	}
	return out, nil
}
func savedGeometryIndex(s string) (int64, error) {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || strconv.FormatInt(n, 10) != s {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}
func savedOBJMesh(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedGeometryLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	vertices := make([]any, 0)
	faces := make([]any, 0)
	indices := 0
	for _, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, _, _ = strings.Cut(line, "#")
		p := strings.Fields(line)
		if len(p) == 0 {
			continue
		}
		switch p[0] {
		case "v":
			if len(vertices) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			v, e := savedGeometryVertex(p[1:])
			if e != nil {
				return nil, e
			}
			vertices = append(vertices, v)
		case "f":
			if len(faces) >= 1024 || len(p) > 65 || indices+len(p)-1 > 16384 {
				return nil, al.Reject(al.Limit)
			}
			if len(p) < 4 {
				return nil, invalid
			}
			face := make([]any, 0, len(p)-1)
			for _, s := range p[1:] {
				n, e := savedGeometryIndex(s)
				if e != nil || n == 0 {
					return nil, invalid
				}
				if n < 0 {
					n = int64(len(vertices)) + n
				} else {
					n--
				}
				if n < 0 || n >= int64(len(vertices)) {
					return nil, invalid
				}
				face = append(face, n)
			}
			indices += len(face)
			faces = append(faces, face)
		default:
			return nil, invalid
		}
	}
	return savedMeshOutput(ctx, al.Inputs{"vertices": vertices, "faces": faces})
}
func savedPLYMesh(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedGeometryLines(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(lines) < 3 || lines[0] != "ply" || lines[1] != "format ascii 1.0" {
		return nil, invalid
	}
	at := 2
	next := func() []string {
		for at < len(lines) {
			p := strings.Fields(lines[at])
			at++
			if len(p) > 0 && p[0] == "comment" {
				continue
			}
			return p
		}
		return nil
	}
	element := func(name string, cap int64) (int, error) {
		p := next()
		if len(p) != 3 || p[0] != "element" || p[1] != name {
			return 0, invalid
		}
		n, e := savedGeometryIndex(p[2])
		if e != nil || n < 0 {
			return 0, invalid
		}
		if n > cap {
			return 0, al.Reject(al.Limit)
		}
		return int(n), nil
	}
	nv, e := element("vertex", 4096)
	if e != nil {
		return nil, e
	}
	for _, axis := range []string{"x", "y", "z"} {
		p := next()
		if len(p) != 3 || p[0] != "property" || p[1] != "float" && p[1] != "double" || p[2] != axis {
			return nil, invalid
		}
	}
	nf, e := element("face", 1024)
	if e != nil {
		return nil, e
	}
	if strings.Join(next(), " ") != "property list uchar int vertex_indices" || strings.Join(next(), " ") != "end_header" || len(lines)-at != nv+nf {
		return nil, invalid
	}
	vertices := make([]any, 0, nv)
	faces := make([]any, 0, nf)
	for i := 0; i < nv; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, e := savedGeometryVertex(strings.Fields(lines[at]))
		if e != nil {
			return nil, e
		}
		vertices = append(vertices, v)
		at++
	}
	indices := 0
	for i := 0; i < nf; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := strings.Fields(lines[at])
		at++
		if len(p) < 4 {
			return nil, invalid
		}
		n, e := savedGeometryIndex(p[0])
		if e != nil || n != int64(len(p)-1) {
			return nil, invalid
		}
		if n > 64 || indices+int(n) > 16384 {
			return nil, al.Reject(al.Limit)
		}
		face := make([]any, 0, int(n))
		for _, x := range p[1:] {
			v, e := savedGeometryIndex(x)
			if e != nil || v < 0 || v >= int64(nv) {
				return nil, invalid
			}
			face = append(face, v)
		}
		indices += len(face)
		faces = append(faces, face)
	}
	return savedMeshOutput(ctx, al.Inputs{"vertices": vertices, "faces": faces})
}
