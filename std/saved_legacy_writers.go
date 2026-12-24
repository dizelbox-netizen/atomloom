package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const savedLegacyWriterCap = 256 << 10

func registerSavedLegacyWriters(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"worksheet.encode_dbf_records", al.Ports{"fields": al.Records, "records": al.Records, "updated_date": al.String}, al.String, savedDBFWrite},
		{"worksheet.encode_sylk_cells", al.Ports{"records": al.Records}, al.String, savedSYLKWrite},
		{"file.encode_rtf_plain", al.Ports{"text": al.String}, al.String, savedRTFWrite},
		{"file.encode_motorola_srec_segments", al.Ports{"document": al.Object}, al.String, savedSRECWrite},
		{"file.decode_sfnt_table_payloads", al.Ports{"bytes_base64": al.String}, al.Object, savedSFNTPayloadRead},
		{"file.encode_sfnt_table_payloads", al.Ports{"font": al.Object}, al.String, savedSFNTPayloadWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedLegacyWriterBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedLegacyWriterCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedLegacyWriterOut(ctx context.Context, v any) (any, error) {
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
func savedLegacyWriterEncoded(ctx context.Context, b []byte) (any, error) {
	if len(b) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	return savedLegacyWriterOut(ctx, base64.StdEncoding.EncodeToString(b))
}
func savedLegacyWriterText(ctx context.Context, s string) (any, error) {
	if len(s) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	return savedLegacyWriterOut(ctx, s)
}
func savedDBFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rawFields, fok := in["fields"].([]any)
	rows, rok := in["records"].([]any)
	date, dok := in["updated_date"].(string)
	if len(in) != 3 || !fok || !rok || !dok {
		return nil, bad
	}
	t, e := time.Parse("2006-01-02", date)
	if e != nil || t.Format("2006-01-02") != date || t.Year() < 1900 || t.Year() > 2155 {
		return nil, bad
	}
	if len(rawFields) > 128 || len(rows) > 4096 || len(rows)*len(rawFields) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	type field struct {
		name, kind string
		width, dec int
	}
	fields := []field{}
	seen := map[string]bool{}
	recordWidth := 1
	header := 33 + 32*len(rawFields)
	out := make([]byte, header)
	out[0], out[1], out[2], out[3] = 3, byte(t.Year()-1900), byte(t.Month()), byte(t.Day())
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(rows)))
	binary.LittleEndian.PutUint16(out[8:10], uint16(header))
	out[header-1] = 13
	for i, raw := range rawFields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f, ok := raw.(al.Inputs)
		if !ok || (len(f) != 4 && len(f) != 5) {
			return nil, bad
		}
		name, nok := f["name"].(string)
		kind, kok := f["type"].(string)
		w, wok := f["width"].(int64)
		dec, dok := f["decimals"].(int64)
		if !nok || !kok || !wok || !dok || len(name) > 10 || !savedASCIIName(name) || seen[strings.ToUpper(name)] || w < 1 || w > 255 || dec < 0 || dec > 255 {
			return nil, bad
		}
		if len(f) == 5 {
			off, ok := f["offset"].(int64)
			if !ok || off != int64(recordWidth) {
				return nil, bad
			}
		}
		switch kind {
		case "C":
			if dec != 0 {
				return nil, bad
			}
		case "N":
			if dec >= w || w > 20 {
				return nil, bad
			}
		case "L":
			if w != 1 || dec != 0 {
				return nil, bad
			}
		case "D":
			if w != 8 || dec != 0 {
				return nil, bad
			}
		default:
			return nil, bad
		}
		seen[strings.ToUpper(name)] = true
		fields = append(fields, field{name, kind, int(w), int(dec)})
		p := 32 + i*32
		copy(out[p:p+11], name)
		out[p+11] = kind[0]
		binary.LittleEndian.PutUint32(out[p+12:p+16], uint32(recordWidth))
		out[p+16], out[p+17] = byte(w), byte(dec)
		recordWidth += int(w)
	}
	if recordWidth > 65535 || header+len(rows)*recordWidth+1 > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	binary.LittleEndian.PutUint16(out[10:12], uint16(recordWidth))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		ord, ook := r["ordinal"].(int64)
		deleted, dok := r["deleted"].(bool)
		values, vok := r["values"].(al.Inputs)
		if !ook || !dok || !vok || ord != int64(i) || len(values) != len(fields) {
			return nil, bad
		}
		marker := byte(' ')
		if deleted {
			marker = '*'
		}
		out = append(out, marker)
		for _, f := range fields {
			v, p := values[f.name]
			if !p {
				return nil, bad
			}
			s := ""
			switch f.kind {
			case "C":
				var ok bool
				s, ok = v.(string)
				if !ok || strings.HasSuffix(s, " ") {
					return nil, bad
				}
				for _, c := range []byte(s) {
					if c < 32 || c > 126 {
						return nil, bad
					}
				}
				if len(s) > f.width {
					return nil, bad
				}
				s += strings.Repeat(" ", f.width-len(s))
			case "N":
				if v != nil {
					n := int64(0)
					if f.dec == 0 {
						var ok bool
						n, ok = v.(int64)
						if !ok {
							return nil, bad
						}
					} else {
						r, ok := v.(al.Inputs)
						if !ok || len(r) != 2 {
							return nil, bad
						}
						m, mok := r["minor"].(int64)
						scale, sok := r["scale"].(int64)
						if !mok || !sok || scale != int64(f.dec) {
							return nil, bad
						}
						n = m
					}
					sign := ""
					mag := uint64(n)
					if n < 0 {
						sign = "-"
						mag = uint64(-(n + 1)) + 1
					}
					digits := strconv.FormatUint(mag, 10)
					if f.dec > 0 {
						if len(digits) <= f.dec {
							digits = strings.Repeat("0", f.dec+1-len(digits)) + digits
						}
						digits = digits[:len(digits)-f.dec] + "." + digits[len(digits)-f.dec:]
					}
					s = sign + digits
				}
				if len(s) > f.width {
					return nil, bad
				}
				s = strings.Repeat(" ", f.width-len(s)) + s
			case "L":
				s = "?"
				if v != nil {
					b, ok := v.(bool)
					if !ok {
						return nil, bad
					}
					if b {
						s = "T"
					} else {
						s = "F"
					}
				}
			case "D":
				s = "        "
				if v != nil {
					x, ok := v.(string)
					if !ok {
						return nil, bad
					}
					d, e := time.Parse("2006-01-02", x)
					if e != nil || d.Year() < 1 || d.Format("2006-01-02") != x {
						return nil, bad
					}
					s = d.Format("20060102")
				}
			}
			out = append(out, s...)
		}
	}
	out = append(out, 26)
	return savedLegacyWriterEncoded(ctx, out)
}
func savedSYLKWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[[2]int64]bool{}
	var out strings.Builder
	out.WriteString("ID;P\n")
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		row, rok := r["row"].(int64)
		col, cok := r["column"].(int64)
		v, p := r["value"]
		k := [2]int64{row, col}
		if !rok || !cok || !p || row < 1 || row > 1048576 || col < 1 || col > 16384 || seen[k] {
			return nil, bad
		}
		seen[k] = true
		s := ""
		switch x := v.(type) {
		case int64:
			s = strconv.FormatInt(x, 10)
		case bool:
			if x {
				s = "TRUE"
			} else {
				s = "FALSE"
			}
		case string:
			if !utf8.ValidString(x) || strings.ContainsRune(x, utf8.RuneError) {
				return nil, bad
			}
			for _, c := range []byte(x) {
				if c < 32 || c == 127 {
					return nil, bad
				}
			}
			s = "\"" + strings.ReplaceAll(x, "\"", "\"\"") + "\""
		default:
			return nil, bad
		}
		fmt.Fprintf(&out, "C;X%d;Y%d;K%s\n", col, row, s)
		if out.Len() > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("E\n")
	return savedLegacyWriterText(ctx, out.String())
}
func savedRTFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return nil, bad
	}
	if len(s) > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("{\\rtf1\\ansi ")
	for _, c := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch c {
		case '\n':
			out.WriteString("\\par ")
		case '\t':
			out.WriteString("\\tab ")
		case '\\', '{', '}':
			out.WriteByte('\\')
			out.WriteRune(c)
		default:
			if c < 32 || c == 127 {
				return nil, bad
			}
			if c < 127 {
				out.WriteRune(c)
			} else {
				for _, unit := range utf16.Encode([]rune{c}) {
					fmt.Fprintf(&out, "\\u%d?", int16(unit))
				}
			}
		}
		if out.Len() > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteByte('}')
	return savedLegacyWriterText(ctx, out.String())
}
func savedSRECWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 2 {
		return nil, bad
	}
	segments, sok := d["segments"].([]any)
	entry, eok := d["entry_address"].(int64)
	if !sok || !eok || len(segments) == 0 || entry < 0 || entry > math.MaxUint32 {
		return nil, bad
	}
	if len(segments) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	type seg struct {
		address uint64
		data    []byte
	}
	rows := []seg{}
	max := uint64(entry)
	previous := int64(-1)
	total := 0
	for _, raw := range segments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		addr, aok := r["address"].(int64)
		n, nok := r["bytes"].(int64)
		if !aok || !nok || addr < 0 || addr > math.MaxUint32 || n < 1 || n > 65536 || addr <= previous || n > int64(math.MaxUint32)+1-addr {
			return nil, bad
		}
		b, e := savedLegacyWriterBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		if int64(len(b)) != n {
			return nil, bad
		}
		total += len(b)
		if total > 65536 {
			return nil, al.Reject(al.Limit)
		}
		previous = addr + n
		if uint64(previous-1) > max {
			max = uint64(previous - 1)
		}
		rows = append(rows, seg{uint64(addr), b})
	}
	width := 2
	if max > 0xffff {
		width = 3
	}
	if max > 0xffffff {
		width = 4
	}
	var out strings.Builder
	count := 0
	emit := func(kind byte, addr uint64, bytesN int, data []byte) error {
		r := []byte{byte(bytesN + len(data) + 1)}
		for j := bytesN - 1; j >= 0; j-- {
			r = append(r, byte(addr>>uint(8*j)))
		}
		r = append(r, data...)
		var sum byte
		for _, b := range r {
			sum += b
		}
		r = append(r, 255-sum)
		out.WriteByte('S')
		out.WriteByte(kind)
		out.WriteString(strings.ToUpper(hex.EncodeToString(r)) + "\n")
		if out.Len() > savedLegacyWriterCap {
			return al.Reject(al.Limit)
		}
		return nil
	}
	for _, r := range rows {
		a, data := r.address, r.data
		for len(data) > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			n := len(data)
			if n > 64 {
				n = 64
			}
			if e := emit(byte('1'+width-2), a, width, data[:n]); e != nil {
				return nil, e
			}
			count++
			if count > 8190 {
				return nil, al.Reject(al.Limit)
			}
			a += uint64(n)
			data = data[n:]
		}
	}
	if e := emit('5', uint64(count), 2, nil); e != nil {
		return nil, e
	}
	if e := emit(byte('9'-(width-2)), uint64(entry), width, nil); e != nil {
		return nil, e
	}
	return savedLegacyWriterText(ctx, out.String())
}
func savedSFNTWriterTag(s string) bool {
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
func savedSFNTWriterSum(tag string, b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		if tag == "head" && i == 8 {
			continue
		}
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}
func savedSFNTPayloadRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	meta, e := savedSFNTTables(ctx, al.Inputs{"data": in["bytes_base64"]})
	if e != nil {
		return nil, e
	}
	m := meta.(al.Inputs)
	entries := m["tables"].([]any)
	tables := []any{}
	type span struct{ a, b int }
	spans := []span{}
	prev := ""
	hasHead := false
	for i, raw := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		tag := r["tag"].(string)
		start, n := int(r["offset"].(int64)), int(r["bytes"].(int64))
		if !savedSFNTWriterTag(tag) || i > 0 && tag <= prev || r["matches"] != true {
			return nil, bad
		}
		prev = tag
		end := start + (n+3)&^3
		spans = append(spans, span{start, end})
		data := append([]byte{}, b[start:start+n]...)
		if tag == "head" {
			hasHead = true
			for k := 8; k < 12; k++ {
				data[k] = 0
			}
		}
		tables = append(tables, al.Inputs{"tag": tag, "data_base64": base64.StdEncoding.EncodeToString(data)})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].a < spans[j].a })
	at := 12 + 16*len(entries)
	for _, s := range spans {
		if s.a != at {
			return nil, bad
		}
		at = s.b
	}
	if at != len(b) || hasHead && savedSFNTWriterSum("", b) != 0xb1b0afba {
		return nil, bad
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"format": m["format"], "tables": tables})
}
func savedSFNTPayloadWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	f, ok := in["font"].(al.Inputs)
	if len(in) != 1 || !ok || len(f) != 2 {
		return nil, bad
	}
	format, fok := f["format"].(string)
	rows, rok := f["tables"].([]any)
	if !fok || !rok || len(rows) == 0 {
		return nil, bad
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	magic := uint32(0x00010000)
	if format == "opentype" {
		magic = 0x4f54544f
	} else if format != "truetype" {
		return nil, bad
	}
	type table struct {
		tag  string
		data []byte
		sum  uint32
	}
	tables := []table{}
	seen := map[string]bool{}
	length := 12 + 16*len(rows)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		tag, tok := r["tag"].(string)
		if !tok || !savedSFNTWriterTag(tag) || seen[tag] {
			return nil, bad
		}
		seen[tag] = true
		data, e := savedLegacyWriterBytes(r["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(data) == 0 || tag == "head" && (len(data) < 12 || binary.BigEndian.Uint32(data[8:12]) != 0) {
			return nil, bad
		}
		length += (len(data) + 3) &^ 3
		if length > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		tables = append(tables, table{tag, data, savedSFNTWriterSum(tag, data)})
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	out := make([]byte, 12+16*len(tables), length)
	u := binary.BigEndian.PutUint16
	U := binary.BigEndian.PutUint32
	U(out[:4], magic)
	u(out[4:6], uint16(len(tables)))
	power, selector := 1, 0
	for power*2 <= len(tables) {
		power *= 2
		selector++
	}
	u(out[6:8], uint16(16*power))
	u(out[8:10], uint16(selector))
	u(out[10:12], uint16(16*len(tables)-16*power))
	head := -1
	for i, t := range tables {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := 12 + i*16
		copy(out[p:p+4], t.tag)
		U(out[p+4:p+8], t.sum)
		U(out[p+8:p+12], uint32(len(out)))
		U(out[p+12:p+16], uint32(len(t.data)))
		if t.tag == "head" {
			head = len(out)
		}
		out = append(out, t.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	if head >= 0 {
		U(out[head+8:head+12], 0xb1b0afba-savedSFNTWriterSum("", out))
	}
	return savedLegacyWriterEncoded(ctx, out)
}
