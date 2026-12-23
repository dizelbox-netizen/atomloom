package std

import (
	"context"
	"encoding/base64"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"time"
)

func registerSavedBusinessWriters(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind       al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_edifact_segments", "document", al.Object, savedEDIFACTWrite},
		{"file.encode_x12_interchange", "document", al.Object, savedX12Write},
		{"file.encode_qif_bank_records", "records", al.Records, savedQIFWrite},
		{"file.encode_ldif_records", "records", al.Records, savedLDIFWrite},
		{"file.encode_fasta_records", "records", al.Records, savedFASTAWrite},
		{"file.encode_fastq_records", "records", al.Records, savedFASTQWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: al.String, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedBusinessWriterASCII(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) > savedBusinessCap {
		return "", false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return "", false
		}
	}
	return s, true
}
func savedBusinessWriterFinish(ctx context.Context, out *strings.Builder) (any, error) {
	if out.Len() > savedBusinessCap {
		return nil, al.Reject(al.Limit)
	}
	return savedBusinessOutput(ctx, out.String())
}
func savedBusinessWriterDelims(d al.Inputs, keys ...string) ([]byte, bool) {
	seen := map[byte]bool{}
	out := []byte{}
	for _, k := range keys {
		s, ok := d[k].(string)
		if !ok || len(s) != 1 {
			return nil, false
		}
		c := s[0]
		if c <= 32 || c >= 127 || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || seen[c] {
			return nil, false
		}
		seen[c] = true
		out = append(out, c)
	}
	return out, true
}
func savedEDIFACTWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 6 {
		return nil, bad
	}
	delim, ok := savedBusinessWriterDelims(d, "component", "element", "decimal", "release", "terminator")
	if !ok || delim[2] != '.' && delim[2] != ',' {
		return nil, bad
	}
	segments, ok := d["segments"].([]any)
	if !ok || len(segments) == 0 {
		return nil, bad
	}
	if len(segments) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	out.WriteString("UNA")
	out.Write(delim[:4])
	out.WriteByte(' ')
	out.WriteByte(delim[4])
	cells := 0
	for _, raw := range segments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		seg, ok := raw.(al.Inputs)
		if !ok || len(seg) != 2 {
			return nil, bad
		}
		tag, tok := seg["tag"].(string)
		elements, eok := seg["elements"].([]any)
		if !tok || !eok || !savedEDIIdentifier(tag, 3, 3) {
			return nil, bad
		}
		out.WriteString(tag)
		for _, raw := range elements {
			components, ok := raw.([]any)
			if !ok || len(components) == 0 {
				return nil, bad
			}
			out.WriteByte(delim[1])
			for j, c := range components {
				v, ok := savedBusinessWriterASCII(c)
				if !ok {
					return nil, bad
				}
				if j > 0 {
					out.WriteByte(delim[0])
				}
				for _, ch := range []byte(v) {
					if ch == delim[0] || ch == delim[1] || ch == delim[2] || ch == delim[3] || ch == delim[4] {
						out.WriteByte(delim[3])
					}
					out.WriteByte(ch)
				}
				cells++
				if cells > 16384 || out.Len() > savedBusinessCap {
					return nil, al.Reject(al.Limit)
				}
			}
		}
		out.WriteByte(delim[4])
		if out.Len() > savedBusinessCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBusinessWriterFinish(ctx, &out)
}
func savedX12Write(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	d, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(d) != 5 {
		return nil, bad
	}
	delim, ok := savedBusinessWriterDelims(d, "element", "repetition", "component", "terminator")
	if !ok {
		return nil, bad
	}
	segments, ok := d["segments"].([]any)
	if !ok || len(segments) < 2 {
		return nil, bad
	}
	if len(segments) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	widths := []int{2, 10, 2, 10, 2, 15, 2, 15, 6, 4, 1, 5, 9, 1, 1, 1}
	cells := 0
	var out strings.Builder
	for i, raw := range segments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		seg, ok := raw.(al.Inputs)
		if !ok || len(seg) != 2 {
			return nil, bad
		}
		tag, tok := seg["tag"].(string)
		elements, eok := seg["elements"].([]any)
		if !tok || !eok || !savedEDIIdentifier(tag, 2, 3) || len(elements) == 0 {
			return nil, bad
		}
		if i == 0 {
			if tag != "ISA" || len(elements) != 16 {
				return nil, bad
			}
		} else if tag == "ISA" {
			return nil, bad
		}
		if (i == len(segments)-1) != (tag == "IEA") {
			return nil, bad
		}
		out.WriteString(tag)
		for j, raw := range elements {
			v, ok := savedBusinessWriterASCII(raw)
			if !ok || strings.IndexByte(v, delim[0]) >= 0 || strings.IndexByte(v, delim[3]) >= 0 {
				return nil, bad
			}
			if i == 0 {
				if len(v) != widths[j] || j == 10 && v != string(delim[1]) || j == 11 && v != "00501" || j == 15 && v != string(delim[2]) {
					return nil, bad
				}
			}
			out.WriteByte(delim[0])
			out.WriteString(v)
			cells++
			if cells > 16384 || out.Len() > savedBusinessCap {
				return nil, al.Reject(al.Limit)
			}
		}
		out.WriteByte(delim[3])
		if out.Len() > savedBusinessCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBusinessWriterFinish(ctx, &out)
}
func savedBusinessWriterRows(ctx context.Context, in al.Inputs, limit int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > limit {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func savedQIFWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBusinessWriterRows(ctx, in, 4096)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	out.WriteString("!Type:Bank\n")
	optional := []struct{ name, tag string }{{"payee", "P"}, {"memo", "M"}, {"reference", "N"}, {"category", "L"}, {"cleared", "C"}}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		ordinal, ook := r["ordinal"].(int64)
		date, dok := r["date"].(string)
		amount, aok := r["amount_minor"].(int64)
		if !ook || !dok || !aok || ordinal != int64(i) {
			return nil, bad
		}
		t, e := time.Parse("2006-01-02", date)
		if e != nil || t.Year() < 1 || t.Year() > 9999 || t.Format("2006-01-02") != date {
			return nil, bad
		}
		mag := uint64(amount)
		sign := ""
		if amount < 0 {
			mag = uint64(-(amount + 1)) + 1
			sign = "-"
		}
		fmt.Fprintf(&out, "D%s\nT%s%d.%02d\n", date, sign, mag/100, mag%100)
		fields := 3
		for _, field := range optional {
			if raw, p := r[field.name]; p {
				v, ok := savedBusinessWriterASCII(raw)
				if !ok || len(v) > 4096 || field.name == "cleared" && v != "" && v != "*" && v != "X" && v != "R" {
					return nil, bad
				}
				out.WriteString(field.tag + v + "\n")
				fields++
			}
		}
		if fields != len(r) {
			return nil, bad
		}
		out.WriteString("^\n")
		if out.Len() > savedBusinessCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBusinessWriterFinish(ctx, &out)
}
func savedLDIFWriterLine(name string, raw any, dn bool) (string, bool) {
	if len(name) == 0 || len(name) > 128 {
		return "", false
	}
	for i, c := range []byte(name) {
		alpha := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !alpha && (i == 0 || !(c >= '0' && c <= '9' || c == '-')) {
			return "", false
		}
	}
	lower := strings.ToLower(name)
	if !dn && (lower == "dn" || lower == "changetype" || lower == "control" || lower == "version") {
		return "", false
	}
	if s, ok := savedBusinessWriterASCII(raw); ok {
		if strings.HasPrefix(s, " ") || strings.HasPrefix(s, ":") || strings.HasPrefix(s, "<") || strings.HasSuffix(s, " ") || dn && s == "" {
			return "", false
		}
		if len(name)+2+len(s) > 16384 {
			return "", false
		}
		return name + ": " + s + "\n", true
	}
	obj, ok := raw.(al.Inputs)
	if !ok || len(obj) != 1 {
		return "", false
	}
	s, ok := obj["bytes_base64"].(string)
	if !ok || len(s) > 16384 || dn && s == "" {
		return "", false
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s || len(name)+3+len(s) > 16384 {
		return "", false
	}
	return name + ":: " + s + "\n", true
}
func savedLDIFWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBusinessWriterRows(ctx, in, 1024)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	out.WriteString("version: 1\n\n")
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		dn, ok := savedLDIFWriterLine("dn", r["dn"], true)
		attrs, aok := r["attributes"].([]any)
		if !ok || !aok {
			return nil, bad
		}
		out.WriteString(dn)
		for _, raw := range attrs {
			a, ok := raw.(al.Inputs)
			if !ok || len(a) != 2 {
				return nil, bad
			}
			name, nok := a["name"].(string)
			if !nok {
				return nil, bad
			}
			line, ok := savedLDIFWriterLine(name, a["value"], false)
			if !ok {
				return nil, bad
			}
			out.WriteString(line)
			total++
			if total > 8192 || out.Len() > savedBusinessCap {
				return nil, al.Reject(al.Limit)
			}
		}
		out.WriteByte('\n')
		if out.Len() > savedBusinessCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBusinessWriterFinish(ctx, &out)
}
func savedFASTAWrite(ctx context.Context, in al.Inputs) (any, error) {
	return savedSequenceWrite(ctx, in, false)
}
func savedFASTQWrite(ctx context.Context, in al.Inputs) (any, error) {
	return savedSequenceWrite(ctx, in, true)
}
func savedSequenceWrite(ctx context.Context, in al.Inputs, quality bool) (any, error) {
	rows, e := savedBusinessWriterRows(ctx, in, 1024)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		need := 3
		if quality {
			need = 4
		}
		if !ok || len(r) != need {
			return nil, bad
		}
		id, iok := savedBusinessWriterASCII(r["id"])
		desc, dok := savedBusinessWriterASCII(r["description"])
		seq, sok := savedBusinessWriterASCII(r["sequence"])
		if !iok || !dok || !sok || id == "" || strings.ContainsRune(id, ' ') || strings.HasPrefix(desc, " ") || !savedSequenceLetters(seq) {
			return nil, bad
		}
		header := id
		if desc != "" {
			header += " " + desc
		}
		if len(header) > 4096 {
			return nil, bad
		}
		marker := ">"
		if quality {
			marker = "@"
		}
		out.WriteString(marker + header + "\n" + seq + "\n")
		if quality {
			q, ok := savedBusinessWriterASCII(r["quality"])
			if !ok || len(q) != len(seq) || strings.ContainsRune(q, ' ') {
				return nil, bad
			}
			out.WriteString("+\n" + q + "\n")
		}
		if out.Len() > savedBusinessCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBusinessWriterFinish(ctx, &out)
}
