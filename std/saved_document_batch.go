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
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedBatchBytes = 256 << 10
const savedBatchRows = 1024

func registerSavedDocumentBatch(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "archive.ar_member_manifest", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Records, Effect: al.Pure}, Apply: savedARManifest},
		{Descriptor: al.Spec{Name: "archive.group_identical_content", Version: "1.0.0", Inputs: al.Ports{"manifest": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: savedIdenticalContent},
		{Descriptor: al.Spec{Name: "encoding.utf32_decode", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.String, Effect: al.Pure}, Apply: savedUTF32},
		{Descriptor: al.Spec{Name: "encoding.inspect_text_bytes", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure}, Apply: savedTextBytes},
		{Descriptor: al.Spec{Name: "worksheet.inspect_dbf_schema", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure}, Apply: savedDBFSchema},
		{Descriptor: al.Spec{Name: "worksheet.decode_sylk_cells", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure}, Apply: savedSYLK},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func savedData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedBatchBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedBatchBytes {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return b, nil
}
func savedOutput(ctx context.Context, v any) (any, error) {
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
func savedASCIIName(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_.-", rune(c))) {
			return false
		}
	}
	return true
}
func savedARManifest(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedData(ctx, in)
	if e != nil {
		return nil, e
	}
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		return nil, al.Reject(al.Invalid)
	}
	b = b[8:]
	out := make([]any, 0)
	seen := map[string]bool{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedBatchRows {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 60 || string(b[58:60]) != "`\n" {
			return nil, al.Reject(al.Invalid)
		}
		name := strings.TrimSuffix(strings.TrimRight(string(b[:16]), " "), "/")
		if !savedASCIIName(name) || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		// Admit only ordinary decimal/octal metadata, not GNU/BSD special members.
		for _, f := range []struct{ a, b, base int }{{16, 28, 10}, {28, 34, 10}, {34, 40, 10}, {40, 48, 8}} {
			s := strings.TrimRight(string(b[f.a:f.b]), " ")
			if s == "" {
				return nil, al.Reject(al.Invalid)
			}
			for _, c := range []byte(s) {
				if c < '0' || int(c-'0') >= f.base {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		mode, er := strconv.ParseUint(strings.TrimRight(string(b[40:48]), " "), 8, 32)
		if er != nil || mode&0170000 != 0 && mode&0170000 != 0100000 {
			return nil, al.Reject(al.Invalid)
		}
		sz := strings.TrimRight(string(b[48:58]), " ")
		for _, c := range []byte(sz) {
			if c < '0' || c > '9' {
				return nil, al.Reject(al.Invalid)
			}
		}
		n, er := strconv.ParseUint(sz, 10, 32)
		if er != nil || n > uint64(len(b)-60) {
			return nil, al.Reject(al.Invalid)
		}
		v := b[60 : 60+int(n)]
		sum := sha256.Sum256(v)
		seen[name] = true
		out = append(out, al.Inputs{"path": name, "kind": "file", "bytes": int64(n), "sha256": hex.EncodeToString(sum[:])})
		b = b[60+int(n):]
		if n%2 != 0 {
			if len(b) == 0 || b[0] != '\n' {
				return nil, al.Reject(al.Invalid)
			}
			b = b[1:]
		}
	}
	return savedOutput(ctx, out)
}
func savedIdenticalContent(ctx context.Context, in al.Inputs) (any, error) {
	rows, ok := in["manifest"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > savedBatchRows {
		return nil, al.Reject(al.Limit)
	}
	type claim struct {
		n     int64
		paths []string
	}
	groups := map[string]claim{}
	paths := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		path, pok := r["path"].(string)
		kind, kok := r["kind"].(string)
		n, nok := r["bytes"].(int64)
		rawSum, hasSum := r["sha256"]
		sum, sok := rawSum.(string)
		if !pok || !kok || !nok || !hasSum || n < 0 || path == "" || !utf8.ValidString(path) || strings.ContainsRune(path, '\uFFFD') || paths[path] {
			return nil, al.Reject(al.Invalid)
		}
		if len(path) > 1024 {
			return nil, al.Reject(al.Limit)
		}
		paths[path] = true
		if kind == "directory" {
			if n != 0 || r["sha256"] != nil {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		if kind != "file" || !sok || len(sum) != 64 || strings.ToLower(sum) != sum {
			return nil, al.Reject(al.Invalid)
		}
		if _, e := hex.DecodeString(sum); e != nil {
			return nil, al.Reject(al.Invalid)
		}
		g, has := groups[sum]
		if has && g.n != n {
			return nil, al.Reject(al.Conflict)
		}
		g.n = n
		g.paths = append(g.paths, path)
		groups[sum] = g
	}
	keys := make([]string, 0, len(groups))
	for k, g := range groups {
		if len(g.paths) > 1 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		g := groups[k]
		sort.Strings(g.paths)
		p := make([]any, len(g.paths))
		for i, v := range g.paths {
			p[i] = v
		}
		out = append(out, al.Inputs{"sha256": k, "bytes": g.n, "paths": p, "count": int64(len(p))})
	}
	return savedOutput(ctx, out)
}
func savedUTF32(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedData(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(b) < 4 || len(b)%4 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	var order binary.ByteOrder
	switch string(b[:4]) {
	case "\x00\x00\xfe\xff":
		order = binary.BigEndian
	case "\xff\xfe\x00\x00":
		order = binary.LittleEndian
	default:
		return nil, al.Reject(al.Invalid)
	}
	var out strings.Builder
	for i := 4; i < len(b); i += 4 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := order.Uint32(b[i : i+4])
		if v > utf8.MaxRune || v >= 0xd800 && v <= 0xdfff {
			return nil, al.Reject(al.Invalid)
		}
		out.WriteRune(rune(v))
	}
	return savedOutput(ctx, out.String())
}
func savedTextBytes(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedData(ctx, in)
	if e != nil {
		return nil, e
	}
	bom := "none"
	for _, x := range []struct{ sig, name string }{{"\xff\xfe\x00\x00", "utf32le"}, {"\x00\x00\xfe\xff", "utf32be"}, {"\xef\xbb\xbf", "utf8"}, {"\xff\xfe", "utf16le"}, {"\xfe\xff", "utf16be"}} {
		if bytes.HasPrefix(b, []byte(x.sig)) {
			bom = x.name
			break
		}
	}
	var nul, crlf, cr, lf int64
	for i := 0; i < len(b); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch b[i] {
		case 0:
			nul++
		case '\r':
			if i+1 < len(b) && b[i+1] == '\n' {
				crlf++
				i++
			} else {
				cr++
			}
		case '\n':
			lf++
		}
	}
	return savedOutput(ctx, al.Inputs{"bytes": int64(len(b)), "bom": bom, "valid_utf8": utf8.Valid(b), "nul_bytes": nul, "crlf": crlf, "cr": cr, "lf": lf})
}
func savedDBFSchema(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedData(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(b) < 33 || b[0] != 3 {
		return nil, al.Reject(al.Invalid)
	}
	count := int64(binary.LittleEndian.Uint32(b[4:8]))
	header := int(binary.LittleEndian.Uint16(b[8:10]))
	width := int(binary.LittleEndian.Uint16(b[10:12]))
	if header < 33 || (header-33)%32 != 0 || header > len(b) || b[header-1] != 13 || width < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if (header-33)/32 > 128 {
		return nil, al.Reject(al.Limit)
	}
	end := int64(header) + count*int64(width)
	if end != int64(len(b)) && (end+1 != int64(len(b)) || b[len(b)-1] != 26) {
		return nil, al.Reject(al.Invalid)
	}
	fields := make([]any, 0)
	seen := map[string]bool{}
	offset := 1
	for i := 32; i < header-1; i += 32 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := b[i : i+32]
		z := bytes.IndexByte(f[:11], 0)
		if z < 0 {
			return nil, al.Reject(al.Invalid)
		}
		for _, v := range f[z:11] {
			if v != 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		name := string(f[:z])
		k := f[11]
		n, d := int(f[16]), int(f[17])
		fold := strings.ToUpper(name)
		if !savedASCIIName(name) || seen[fold] || n < 1 {
			return nil, al.Reject(al.Invalid)
		}
		switch k {
		case 'C':
			if d != 0 {
				return nil, al.Reject(al.Invalid)
			}
		case 'N':
			if d >= n || n > 20 {
				return nil, al.Reject(al.Invalid)
			}
		case 'L':
			if n != 1 || d != 0 {
				return nil, al.Reject(al.Invalid)
			}
		case 'D':
			if n != 8 || d != 0 {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		seen[fold] = true
		fields = append(fields, al.Inputs{"name": name, "type": string(k), "width": int64(n), "decimals": int64(d), "offset": int64(offset)})
		offset += n
	}
	if offset != width {
		return nil, al.Reject(al.Invalid)
	}
	return savedOutput(ctx, al.Inputs{"record_count": count, "header_bytes": int64(header), "record_bytes": int64(width), "fields": fields})
}
func savedSYLK(ctx context.Context, in al.Inputs) (any, error) {
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedBatchBytes {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return nil, al.Reject(al.Invalid)
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 2 || lines[0] != "ID;P" || lines[len(lines)-1] != "E" {
		return nil, al.Reject(al.Invalid)
	}
	if len(lines) > savedBatchRows+2 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	seen := map[[2]int64]bool{}
	integer := func(v string) (int64, bool) {
		n, e := strconv.ParseInt(v, 10, 64)
		return n, e == nil && strconv.FormatInt(n, 10) == v
	}
	for _, l := range lines[1 : len(lines)-1] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := strings.SplitN(l, ";", 4)
		if len(p) != 4 || p[0] != "C" || !strings.HasPrefix(p[1], "X") || !strings.HasPrefix(p[2], "Y") || !strings.HasPrefix(p[3], "K") {
			return nil, al.Reject(al.Invalid)
		}
		x, xok := integer(p[1][1:])
		y, yok := integer(p[2][1:])
		k := [2]int64{x, y}
		if !xok || !yok || x < 1 || x > 16384 || y < 1 || y > 1048576 || seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		raw := p[3][1:]
		var v any
		if strings.HasPrefix(raw, "\"") {
			if len(raw) < 2 || !strings.HasSuffix(raw, "\"") {
				return nil, al.Reject(al.Invalid)
			}
			inner := raw[1 : len(raw)-1]
			var b strings.Builder
			for i := 0; i < len(inner); i++ {
				if inner[i] < ' ' || inner[i] == 127 {
					return nil, al.Reject(al.Invalid)
				}
				if inner[i] == '"' {
					if i+1 >= len(inner) || inner[i+1] != '"' {
						return nil, al.Reject(al.Invalid)
					}
					i++
				}
				b.WriteByte(inner[i])
			}
			v = b.String()
		} else if raw == "TRUE" || raw == "FALSE" {
			v = raw == "TRUE"
		} else if n, ok := integer(raw); ok {
			v = n
		} else {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		out = append(out, al.Inputs{"row": y, "column": x, "value": v})
	}
	return savedOutput(ctx, out)
}
