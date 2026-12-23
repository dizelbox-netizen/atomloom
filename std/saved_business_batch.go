package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
	"time"
)

const savedBusinessCap = 256 << 10

func registerSavedBusinessBatch(r *al.Registry) error {
	for _, x := range []struct {
		name string
		out  al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_edifact_segments", al.Object, savedEDIFACT},
		{"file.decode_x12_interchange", al.Object, savedX12},
		{"file.decode_qif_bank_records", al.Records, savedQIF},
		{"file.decode_ldif_records", al.Records, savedLDIF},
		{"file.decode_fasta_records", al.Records, savedFASTA},
		{"file.decode_fastq_records", al.Records, savedFASTQ},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedBusinessText(ctx context.Context, in al.Inputs) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > savedBusinessCap {
		return "", al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.ContainsRune(s, '\r') {
		return "", al.Reject(al.Invalid)
	}
	for _, c := range []byte(s) {
		if c != '\n' && (c < 32 || c > 126) {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func savedBusinessOutput(ctx context.Context, v any) (any, error) {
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
func savedEDIIdentifier(s string, min, max int) bool {
	if len(s) < min || len(s) > max {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func savedEDIFACT(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	component, element, decimal, release, terminator := byte(':'), byte('+'), byte('.'), byte('?'), byte('\'')
	at := 0
	if strings.HasPrefix(s, "UNA") {
		if len(s) < 9 || s[7] != ' ' {
			return nil, invalid
		}
		component, element, decimal, release, terminator = s[3], s[4], s[5], s[6], s[8]
		at = 9
		if decimal != '.' && decimal != ',' {
			return nil, invalid
		}
		seen := map[byte]bool{}
		for _, c := range []byte{component, element, decimal, release, terminator} {
			if c <= 32 || c >= 127 || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || seen[c] {
				return nil, invalid
			}
			seen[c] = true
		}
	}
	out := make([]any, 0)
	cells := 0
	for at < len(s) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if s[at] == '\n' {
			at++
			continue
		}
		if len(out) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		start := at
		for at < len(s) && s[at] != element && s[at] != terminator {
			at++
		}
		if at == len(s) || !savedEDIIdentifier(s[start:at], 3, 3) {
			return nil, invalid
		}
		tag := s[start:at]
		elements := make([]any, 0)
		if s[at] == terminator {
			at++
			out = append(out, al.Inputs{"tag": tag, "elements": elements})
			continue
		}
		at++
		var value strings.Builder
		components := make([]any, 0)
		done := false
		for at < len(s) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c := s[at]
			at++
			if c == release {
				if at >= len(s) {
					return nil, invalid
				}
				v := s[at]
				at++
				if v != component && v != element && v != decimal && v != release && v != terminator {
					return nil, invalid
				}
				value.WriteByte(v)
				continue
			}
			if c == '\n' {
				return nil, invalid
			}
			if c == component || c == element || c == terminator {
				cells++
				if cells > 16384 {
					return nil, al.Reject(al.Limit)
				}
				components = append(components, value.String())
				value.Reset()
				if c != component {
					elements = append(elements, components)
					components = make([]any, 0)
				}
				if c == terminator {
					done = true
					break
				}
			} else {
				value.WriteByte(c)
			}
		}
		if !done {
			return nil, invalid
		}
		out = append(out, al.Inputs{"tag": tag, "elements": elements})
	}
	if len(out) == 0 {
		return nil, invalid
	}
	return savedBusinessOutput(ctx, al.Inputs{"component": string(component), "element": string(element), "decimal": string(decimal), "release": string(release), "terminator": string(terminator), "segments": out})
}
func savedX12(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if len(s) < 106 || !strings.HasPrefix(s, "ISA") {
		return nil, invalid
	}
	element, repetition, component, terminator := s[3], s[82], s[104], s[105]
	seen := map[byte]bool{}
	for _, c := range []byte{element, repetition, component, terminator} {
		if c <= 32 || c >= 127 || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || seen[c] {
			return nil, invalid
		}
		seen[c] = true
	}
	for _, i := range []int{3, 6, 17, 20, 31, 34, 50, 53, 69, 76, 81, 83, 89, 99, 101, 103} {
		if s[i] != element {
			return nil, invalid
		}
	}
	if s[84:89] != "00501" || strings.ContainsRune(s[:105], rune(terminator)) {
		return nil, invalid
	}
	out := make([]any, 0)
	cells := 0
	for s != "" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s = strings.TrimLeft(s, "\n")
		if s == "" {
			break
		}
		x, rest, ok := strings.Cut(s, string(terminator))
		if !ok || strings.ContainsRune(x, '\n') {
			return nil, invalid
		}
		s = rest
		if len(out) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		fields := strings.Split(x, string(element))
		tag := fields[0]
		if !savedEDIIdentifier(tag, 2, 3) || len(fields) < 2 {
			return nil, invalid
		}
		if len(out) == 0 {
			if tag != "ISA" || len(x) != 105 || len(fields) != 17 {
				return nil, invalid
			}
		} else if tag == "ISA" {
			return nil, invalid
		}
		if tag == "IEA" && strings.Trim(s, "\n") != "" {
			return nil, invalid
		}
		cells += len(fields) - 1
		if cells > 16384 {
			return nil, al.Reject(al.Limit)
		}
		elements := make([]any, 0, len(fields)-1)
		for _, v := range fields[1:] {
			elements = append(elements, v)
		}
		out = append(out, al.Inputs{"tag": tag, "elements": elements})
	}
	if len(out) < 2 || out[len(out)-1].(al.Inputs)["tag"] != "IEA" {
		return nil, invalid
	}
	return savedBusinessOutput(ctx, al.Inputs{"element": string(element), "repetition": string(repetition), "component": string(component), "terminator": string(terminator), "segments": out})
}
func savedQIFAmount(s string) (int64, error) {
	invalid := al.Reject(al.Invalid)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || dot && (len(frac) < 1 || len(frac) > 2) {
		return 0, invalid
	}
	for _, c := range []byte(whole + frac) {
		if c < '0' || c > '9' {
			return 0, invalid
		}
	}
	frac += strings.Repeat("0", 2-len(frac))
	v := strings.TrimLeft(whole+frac, "0")
	if v == "" {
		v = "0"
	}
	if neg && v != "0" {
		v = "-" + v
	}
	n, e := strconv.ParseInt(v, 10, 64)
	if e != nil {
		return 0, invalid
	}
	return n, nil
}
func savedQIF(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) < 1 || lines[0] != "!Type:Bank" {
		return nil, invalid
	}
	out := make([]any, 0)
	r := al.Inputs{}
	seen := map[byte]bool{}
	for _, l := range lines[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" {
			return nil, invalid
		}
		if l == "^" {
			if !seen['D'] || !seen['T'] {
				return nil, invalid
			}
			if len(out) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			r["ordinal"] = int64(len(out))
			out = append(out, r)
			r = al.Inputs{}
			seen = map[byte]bool{}
			continue
		}
		k, v := l[0], l[1:]
		if seen[k] || len(v) > 4096 {
			return nil, invalid
		}
		seen[k] = true
		switch k {
		case 'D':
			date, e := time.Parse("2006-01-02", v)
			if e != nil {
				date, e = time.Parse("1/2/2006", v)
			}
			if e != nil || date.Year() < 1 || date.Year() > 9999 {
				return nil, invalid
			}
			r["date"] = date.Format("2006-01-02")
		case 'T':
			n, e := savedQIFAmount(v)
			if e != nil {
				return nil, e
			}
			r["amount_minor"] = n
		case 'P':
			r["payee"] = v
		case 'M':
			r["memo"] = v
		case 'N':
			r["reference"] = v
		case 'L':
			r["category"] = v
		case 'C':
			if v != "" && v != "*" && v != "X" && v != "R" {
				return nil, invalid
			}
			r["cleared"] = v
		default:
			return nil, invalid
		}
	}
	if len(r) != 0 || len(seen) != 0 {
		return nil, invalid
	}
	return savedBusinessOutput(ctx, out)
}
func savedLDIF(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	physical := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	logical := make([]string, 0)
	canFold := false
	for _, l := range physical {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if strings.HasPrefix(l, "#") {
			canFold = false
			continue
		}
		if strings.HasPrefix(l, " ") {
			if !canFold || len(logical) == 0 || logical[len(logical)-1] == "" {
				return nil, invalid
			}
			logical[len(logical)-1] += l[1:]
			if len(logical[len(logical)-1]) > 16384 {
				return nil, al.Reject(al.Limit)
			}
		} else {
			logical = append(logical, l)
			canFold = l != ""
		}
	}
	out := make([]any, 0)
	var dn any
	hasDN := false
	attrs := make([]any, 0)
	flush := func() error {
		if !hasDN {
			if len(attrs) > 0 {
				return invalid
			}
			return nil
		}
		if len(out) >= 1024 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"dn": dn, "attributes": attrs})
		dn = nil
		hasDN = false
		attrs = make([]any, 0)
		return nil
	}
	total := 0
	for i, l := range logical {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" {
			if e := flush(); e != nil {
				return nil, e
			}
			continue
		}
		if i == 0 && l == "version: 1" {
			continue
		}
		name, raw, ok := strings.Cut(l, ":")
		if !ok || name == "" || len(name) > 128 {
			return nil, invalid
		}
		for j, c := range []byte(name) {
			alpha := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
			if !alpha && (j == 0 || !(c >= '0' && c <= '9' || c == '-')) {
				return nil, invalid
			}
		}
		lower := strings.ToLower(name)
		if lower == "changetype" || lower == "control" || lower == "version" {
			return nil, invalid
		}
		var v any
		if strings.HasPrefix(raw, "<") {
			return nil, invalid
		}
		if strings.HasPrefix(raw, ":") {
			raw = strings.TrimPrefix(raw[1:], " ")
			b, e := base64.StdEncoding.Strict().DecodeString(raw)
			if e != nil || base64.StdEncoding.EncodeToString(b) != raw {
				return nil, invalid
			}
			v = al.Inputs{"bytes_base64": raw}
		} else {
			raw = strings.TrimPrefix(raw, " ")
			if strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, ":") || strings.HasPrefix(raw, "<") || strings.HasSuffix(raw, " ") {
				return nil, invalid
			}
			v = raw
		}
		if lower == "dn" {
			if hasDN || raw == "" {
				return nil, invalid
			}
			hasDN = true
			dn = v
		} else {
			if !hasDN {
				return nil, invalid
			}
			total++
			if total > 8192 {
				return nil, al.Reject(al.Limit)
			}
			attrs = append(attrs, al.Inputs{"name": name, "value": v})
		}
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return savedBusinessOutput(ctx, out)
}
func savedSequenceLetters(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '*' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}
func savedSequenceHeader(s string) (string, string, bool) {
	if s == "" || s[0] == ' ' || len(s) > 4096 {
		return "", "", false
	}
	id, desc, _ := strings.Cut(s, " ")
	return id, strings.TrimLeft(desc, " "), id != ""
}
func savedFASTA(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if s == "" {
		return savedBusinessOutput(ctx, []any{})
	}
	out := make([]any, 0)
	id, desc := "", ""
	var sequence strings.Builder
	flush := func() error {
		if id == "" || sequence.Len() == 0 {
			return invalid
		}
		if len(out) >= 1024 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"id": id, "description": desc, "sequence": sequence.String()})
		sequence.Reset()
		return nil
	}
	for _, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if strings.HasPrefix(l, ">") {
			if id != "" {
				if e := flush(); e != nil {
					return nil, e
				}
			}
			var ok bool
			id, desc, ok = savedSequenceHeader(l[1:])
			if !ok {
				return nil, invalid
			}
		} else {
			if id == "" || !savedSequenceLetters(l) {
				return nil, invalid
			}
			sequence.WriteString(l)
		}
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return savedBusinessOutput(ctx, out)
}
func savedFASTQ(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedBusinessText(ctx, in)
	if e != nil {
		return nil, e
	}
	invalid := al.Reject(al.Invalid)
	if s == "" {
		return savedBusinessOutput(ctx, []any{})
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines)%4 != 0 {
		return nil, invalid
	}
	if len(lines)/4 > 1024 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(lines)/4)
	for i := 0; i < len(lines); i += 4 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !strings.HasPrefix(lines[i], "@") || !strings.HasPrefix(lines[i+2], "+") {
			return nil, invalid
		}
		id, desc, ok := savedSequenceHeader(lines[i][1:])
		if !ok || !savedSequenceLetters(lines[i+1]) || len(lines[i+1]) != len(lines[i+3]) || len(lines[i+2]) > 1 && lines[i+2][1:] != lines[i][1:] {
			return nil, invalid
		}
		for _, c := range []byte(lines[i+3]) {
			if c < 33 || c > 126 {
				return nil, invalid
			}
		}
		out = append(out, al.Inputs{"id": id, "description": desc, "sequence": lines[i+1], "quality": lines[i+3]})
	}
	return savedBusinessOutput(ctx, out)
}
