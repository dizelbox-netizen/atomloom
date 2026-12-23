package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

func registerSavedBibliographicBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		out        al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_ris_records", "text", al.Records, savedRIS},
		{"file.decode_libsvm_sparse_rows", "text", al.Records, savedLIBSVM},
		{"file.decode_arff_dense_records", "text", al.Object, savedARFF},
		{"file.decode_gettext_singular_catalog", "text", al.Records, savedPO},
		{"file.decode_marc21_directory", "bytes_base64", al.Records, savedMARC},
		{"file.decode_pls_playlist", "text", al.Records, savedPLS},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

const savedBibCap = 256 << 10

func savedBibLines(ctx context.Context, in al.Inputs) ([]string, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > savedBibCap {
		return nil, al.Reject(al.Limit)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range s {
		if c < 32 && c != '\n' && c != '\t' || c == 127 {
			return nil, al.Reject(al.Invalid)
		}
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	return lines, nil
}
func savedBibOutput(ctx context.Context, v any) (any, error) {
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

var savedRISCode = regexp.MustCompile(`^[A-Z0-9]{2}$`)

func savedRIS(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedBibLines(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	fields := []any{}
	typ := ""
	cells := 0
	bad := al.Reject(al.Invalid)
	for _, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" && typ == "" {
			continue
		}
		if len(l) < 6 || l[2:6] != "  - " || !savedRISCode.MatchString(l[:2]) {
			return nil, bad
		}
		tag, val := l[:2], l[6:]
		if tag == "TY" {
			if typ != "" || len(val) != 4 {
				return nil, bad
			}
			for _, c := range val {
				if c < 'A' || c > 'Z' {
					return nil, bad
				}
			}
			typ = val
			continue
		}
		if typ == "" {
			return nil, bad
		}
		if tag == "ER" {
			if val != "" {
				return nil, bad
			}
			out = append(out, al.Inputs{"type": typ, "fields": fields})
			if len(out) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			fields = []any{}
			typ = ""
			continue
		}
		fields = append(fields, al.Inputs{"tag": tag, "value": val})
		cells++
		if cells > 16384 {
			return nil, al.Reject(al.Limit)
		}
	}
	if typ != "" || len(out) == 0 {
		return nil, bad
	}
	return savedBibOutput(ctx, out)
}

var savedDecimalToken = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
var savedPositiveToken = regexp.MustCompile(`^[1-9][0-9]*$`)

func savedBibDecimal(s string) bool { return len(s) <= 128 && savedDecimalToken.MatchString(s) }
func savedLIBSVM(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedBibLines(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	total := 0
	bad := al.Reject(al.Invalid)
	for _, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if !savedBibDecimal(f[0]) {
			return nil, bad
		}
		features := []any{}
		prev := int64(0)
		for _, s := range f[1:] {
			a, b, ok := strings.Cut(s, ":")
			if !ok || !savedPositiveToken.MatchString(a) || !savedBibDecimal(b) {
				return nil, bad
			}
			i, err := strconv.ParseInt(a, 10, 64)
			if err != nil || i <= prev {
				return nil, bad
			}
			prev = i
			features = append(features, al.Inputs{"index": i, "value": b})
			total++
			if total > 16384 {
				return nil, al.Reject(al.Limit)
			}
		}
		out = append(out, al.Inputs{"label": f[0], "features": features})
		if len(out) > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	if len(out) == 0 {
		return nil, bad
	}
	return savedBibOutput(ctx, out)
}

var savedARFFName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)

func savedARFF(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedBibLines(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	relation := ""
	attrs := []any{}
	rows := []any{}
	kinds := []string{}
	choices := []map[string]bool{}
	names := map[string]bool{}
	data := false
	cells := 0
	for _, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "%") {
			continue
		}
		if data {
			f := strings.Split(l, ",")
			if len(f) != len(attrs) {
				return nil, bad
			}
			row := al.Inputs{}
			for i, v := range f {
				v = strings.TrimSpace(v)
				name := attrs[i].(al.Inputs)["name"].(string)
				if v == "?" {
					row[name] = nil
					continue
				}
				if kinds[i] == "numeric" {
					if !savedBibDecimal(v) {
						return nil, bad
					}
				} else if !choices[i][v] {
					return nil, bad
				}
				row[name] = v
			}
			rows = append(rows, row)
			cells += len(f)
			if len(rows) > 4096 || cells > 16384 {
				return nil, al.Reject(al.Limit)
			}
			continue
		}
		parts := strings.Fields(l)
		switch strings.ToLower(parts[0]) {
		case "@relation":
			if relation != "" || len(parts) != 2 || !savedARFFName.MatchString(parts[1]) {
				return nil, bad
			}
			relation = parts[1]
		case "@attribute":
			if relation == "" || len(parts) < 3 || !savedARFFName.MatchString(parts[1]) || names[parts[1]] {
				return nil, bad
			}
			name := parts[1]
			names[name] = true
			spec := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(l, parts[0])), name))
			kind := "nominal"
			values := []any{}
			seen := map[string]bool{}
			if strings.EqualFold(spec, "numeric") || strings.EqualFold(spec, "real") {
				kind = "numeric"
			} else {
				if len(spec) < 3 || spec[0] != '{' || spec[len(spec)-1] != '}' {
					return nil, bad
				}
				for _, v := range strings.Split(spec[1:len(spec)-1], ",") {
					v = strings.TrimSpace(v)
					if !savedARFFName.MatchString(v) || seen[v] {
						return nil, bad
					}
					seen[v] = true
					values = append(values, v)
					if len(values) > 256 {
						return nil, al.Reject(al.Limit)
					}
				}
			}
			attrs = append(attrs, al.Inputs{"name": name, "kind": kind, "values": values})
			kinds = append(kinds, kind)
			choices = append(choices, seen)
			if len(attrs) > 256 {
				return nil, al.Reject(al.Limit)
			}
		case "@data":
			if relation == "" || len(attrs) == 0 || len(parts) != 1 {
				return nil, bad
			}
			data = true
		default:
			return nil, bad
		}
	}
	if !data {
		return nil, bad
	}
	return savedBibOutput(ctx, al.Inputs{"relation": relation, "attributes": attrs, "rows": rows})
}
func savedPOString(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	var v string
	if json.Unmarshal([]byte(s), &v) != nil || strings.ContainsRune(v, utf8.RuneError) || strings.ContainsRune(v, 0) {
		return "", false
	}
	return v, true
}
func savedPO(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedBibLines(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []any{}
	seen := map[[2]string]bool{}
	ctxt, id := "", ""
	state := 0
	for _, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" || strings.HasPrefix(l, "#") {
			if state != 0 {
				return nil, bad
			}
			if strings.HasPrefix(l, "#~") || strings.HasPrefix(l, "#|") || strings.HasPrefix(l, "#,") {
				return nil, bad
			}
			continue
		}
		key, raw, ok := strings.Cut(l, " ")
		if !ok {
			return nil, bad
		}
		v, ok := savedPOString(raw)
		if !ok {
			return nil, bad
		}
		switch key {
		case "msgctxt":
			if state != 0 || v == "" {
				return nil, bad
			}
			ctxt = v
			state = 1
		case "msgid":
			if state > 1 || v == "" {
				return nil, bad
			}
			id = v
			state = 2
		case "msgstr":
			if state != 2 || seen[[2]string{ctxt, id}] {
				return nil, bad
			}
			seen[[2]string{ctxt, id}] = true
			out = append(out, al.Inputs{"context": ctxt, "id": id, "translation": v})
			ctxt, id = "", ""
			state = 0
			if len(out) > 4096 {
				return nil, al.Reject(al.Limit)
			}
		default:
			return nil, bad
		}
	}
	if state != 0 || len(out) == 0 {
		return nil, bad
	}
	return savedBibOutput(ctx, out)
}
func savedMARCDecimal(b []byte) (int, bool) {
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}
func savedMARC(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["bytes_base64"].(string)
	bad := al.Reject(al.Invalid)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedBibCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, bad
	}
	if len(b) > savedBibCap {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	cells := 0
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(b) < 26 {
			return nil, bad
		}
		n, ok := savedMARCDecimal(b[:5])
		if !ok || n < 26 || n > len(b) {
			return nil, bad
		}
		rec := b[:n]
		b = b[n:]
		base, ok := savedMARCDecimal(rec[12:17])
		if !ok || base < 25 || base >= n || rec[base-1] != 0x1e || rec[n-1] != 0x1d || string(rec[20:24]) != "4500" || (base-25)%12 != 0 {
			return nil, bad
		}
		for _, c := range rec[:24] {
			if c < 32 || c > 126 {
				return nil, bad
			}
		}
		fields := []any{}
		offset := 0
		for i := 24; i < base-1; i += 12 {
			tag := rec[i : i+3]
			if _, ok := savedMARCDecimal(tag); !ok {
				return nil, bad
			}
			size, ok := savedMARCDecimal(rec[i+3 : i+7])
			if !ok || size < 1 {
				return nil, bad
			}
			pos, ok := savedMARCDecimal(rec[i+7 : i+12])
			if !ok || pos != offset || size > n-1-base-pos {
				return nil, bad
			}
			raw := rec[base+pos : base+pos+size]
			if raw[len(raw)-1] != 0x1e {
				return nil, bad
			}
			for _, c := range raw[:len(raw)-1] {
				if c == 0x1e || c == 0x1d {
					return nil, bad
				}
			}
			fields = append(fields, al.Inputs{"tag": string(tag), "offset": int64(pos), "length": int64(size), "data_base64": base64.StdEncoding.EncodeToString(raw[:len(raw)-1])})
			offset += size
			cells++
			if cells > 16384 {
				return nil, al.Reject(al.Limit)
			}
		}
		if offset != n-1-base {
			return nil, bad
		}
		out = append(out, al.Inputs{"leader": string(rec[:24]), "fields": fields})
		if len(out) > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	if len(out) == 0 {
		return nil, bad
	}
	return savedBibOutput(ctx, out)
}
func savedPLS(ctx context.Context, in al.Inputs) (any, error) {
	lines, e := savedBibLines(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	if len(lines) == 0 || !strings.EqualFold(lines[0], "[playlist]") {
		return nil, bad
	}
	items := map[int]al.Inputs{}
	count := -1
	version := false
	for _, l := range lines[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if l == "" {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			return nil, bad
		}
		for _, c := range k {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
				return nil, bad
			}
		}
		k = strings.ToLower(k)
		if k == "numberofentries" {
			if count != -1 || !savedPositiveToken.MatchString(v) {
				return nil, bad
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, bad
			}
			if n > 4096 {
				return nil, al.Reject(al.Limit)
			}
			count = n
			continue
		}
		if k == "version" {
			if version || v != "2" {
				return nil, bad
			}
			version = true
			continue
		}
		field := ""
		suffix := ""
		for _, p := range []string{"file", "title", "length"} {
			if strings.HasPrefix(k, p) {
				field = p
				suffix = k[len(p):]
				break
			}
		}
		if field == "" || !savedPositiveToken.MatchString(suffix) {
			return nil, bad
		}
		i, err := strconv.Atoi(suffix)
		if err != nil {
			return nil, bad
		}
		if i > 4096 {
			return nil, al.Reject(al.Limit)
		}
		row := items[i]
		if row == nil {
			row = al.Inputs{"index": int64(i)}
			items[i] = row
		}
		if _, ok := row[field]; ok {
			return nil, bad
		}
		if field == "length" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < -1 || strconv.FormatInt(n, 10) != v {
				return nil, bad
			}
			row[field] = n
		} else {
			if field == "file" && v == "" {
				return nil, bad
			}
			row[field] = v
		}
	}
	if !version || count <= 0 || len(items) != count {
		return nil, bad
	}
	out := []any{}
	for i := 1; i <= count; i++ {
		row := items[i]
		if row == nil || row["file"] == nil {
			return nil, bad
		}
		out = append(out, row)
	}
	return savedBibOutput(ctx, out)
}
