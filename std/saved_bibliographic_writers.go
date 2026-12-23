package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const savedBibWriterCap = 256 << 10

func registerSavedBibliographicWriters(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind       al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.encode_ris_records", "records", al.Records, savedRISWrite},
		{"file.encode_libsvm_sparse_rows", "rows", al.Records, savedSVMWrite},
		{"file.encode_arff_dense_records", "dataset", al.Object, savedARFFWrite},
		{"file.encode_gettext_singular_catalog", "records", al.Records, savedPOWrite},
		{"file.encode_marc21_records", "records", al.Records, savedMARCWrite},
		{"file.encode_pls_playlist", "records", al.Records, savedPLSWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: al.String, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}

var savedBibWriterDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
var savedBibWriterName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)
var savedBibWriterTag = regexp.MustCompile(`^[A-Z0-9]{2}$`)
var savedBibWriterType = regexp.MustCompile(`^[A-Z]{4}$`)
var savedBibWriterMARCtag = regexp.MustCompile(`^[0-9]{3}$`)

func savedBibWriterString(v any, line bool) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) > savedBibWriterCap || !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) || strings.ContainsRune(s, 0) {
		return "", false
	}
	if line {
		for _, c := range s {
			if c < 32 && c != '\t' || c == 127 {
				return "", false
			}
		}
	}
	return s, true
}
func savedBibWriterRows(ctx context.Context, in al.Inputs, port string) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in[port].([]any)
	if len(in) != 1 || !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}
func savedBibWriterFinish(ctx context.Context, s string) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(s) > savedBibWriterCap {
		return nil, al.Reject(al.Limit)
	}
	return s, nil
}
func savedBibWriterDecimalValue(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) <= 128 && savedBibWriterDecimal.MatchString(s)
}
func savedRISWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBibWriterRows(ctx, in, "records")
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		typ, ok := row["type"].(string)
		fields, fok := row["fields"].([]any)
		if !ok || !fok || !savedBibWriterType.MatchString(typ) {
			return nil, bad
		}
		out.WriteString("TY  - " + typ + "\n")
		for _, f := range fields {
			field, ok := f.(al.Inputs)
			if !ok || len(field) != 2 {
				return nil, bad
			}
			tag, tok := field["tag"].(string)
			v, vok := savedBibWriterString(field["value"], true)
			if !tok || !vok || !savedBibWriterTag.MatchString(tag) || tag == "TY" || tag == "ER" {
				return nil, bad
			}
			total++
			if total > 16384 {
				return nil, al.Reject(al.Limit)
			}
			out.WriteString(tag + "  - " + v + "\n")
			if out.Len() > savedBibWriterCap {
				return nil, al.Reject(al.Limit)
			}
		}
		out.WriteString("ER  - \n")
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBibWriterFinish(ctx, out.String())
}
func savedSVMWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBibWriterRows(ctx, in, "rows")
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		label, lok := savedBibWriterDecimalValue(row["label"])
		features, fok := row["features"].([]any)
		if !lok || !fok {
			return nil, bad
		}
		out.WriteString(label)
		prev := int64(0)
		for _, f := range features {
			field, ok := f.(al.Inputs)
			if !ok || len(field) != 2 {
				return nil, bad
			}
			i, iok := field["index"].(int64)
			v, vok := savedBibWriterDecimalValue(field["value"])
			if !iok || !vok || i <= prev {
				return nil, bad
			}
			prev = i
			total++
			if total > 16384 {
				return nil, al.Reject(al.Limit)
			}
			out.WriteString(" " + strconv.FormatInt(i, 10) + ":" + v)
			if out.Len() > savedBibWriterCap {
				return nil, al.Reject(al.Limit)
			}
		}
		out.WriteByte('\n')
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBibWriterFinish(ctx, out.String())
}
func savedARFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	d, ok := in["dataset"].(al.Inputs)
	bad := al.Reject(al.Invalid)
	if !ok || len(in) != 1 || len(d) != 3 {
		return nil, bad
	}
	relation, rok := d["relation"].(string)
	attrs, aok := d["attributes"].([]any)
	rows, wok := d["rows"].([]any)
	if !rok || !aok || !wok || !savedBibWriterName.MatchString(relation) || len(attrs) == 0 {
		return nil, bad
	}
	if len(attrs) > 256 || len(rows) > 4096 || len(attrs)*len(rows) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	names := []string{}
	kinds := []string{}
	choices := []map[string]bool{}
	seen := map[string]bool{}
	var out strings.Builder
	out.WriteString("@relation " + relation + "\n")
	for _, raw := range attrs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, ok := raw.(al.Inputs)
		if !ok || len(a) != 3 {
			return nil, bad
		}
		name, nok := a["name"].(string)
		kind, kok := a["kind"].(string)
		values, vok := a["values"].([]any)
		if !nok || !kok || !vok || !savedBibWriterName.MatchString(name) || seen[name] {
			return nil, bad
		}
		seen[name] = true
		names = append(names, name)
		kinds = append(kinds, kind)
		cv := map[string]bool{}
		spec := kind
		switch kind {
		case "numeric":
			if len(values) != 0 {
				return nil, bad
			}
		case "nominal":
			if len(values) == 0 {
				return nil, bad
			}
			if len(values) > 256 {
				return nil, al.Reject(al.Limit)
			}
			vs := []string{}
			for _, raw := range values {
				v, ok := raw.(string)
				if !ok || !savedBibWriterName.MatchString(v) || cv[v] {
					return nil, bad
				}
				cv[v] = true
				vs = append(vs, v)
			}
			spec = "{" + strings.Join(vs, ",") + "}"
		default:
			return nil, bad
		}
		choices = append(choices, cv)
		out.WriteString("@attribute " + name + " " + spec + "\n")
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("@data\n")
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != len(names) {
			return nil, bad
		}
		vals := []string{}
		for i, name := range names {
			v, present := row[name]
			if !present {
				return nil, bad
			}
			if v == nil {
				vals = append(vals, "?")
				continue
			}
			s, ok := v.(string)
			if !ok {
				return nil, bad
			}
			if kinds[i] == "numeric" {
				if _, ok := savedBibWriterDecimalValue(s); !ok {
					return nil, bad
				}
			} else if !choices[i][s] {
				return nil, bad
			}
			vals = append(vals, s)
		}
		out.WriteString(strings.Join(vals, ",") + "\n")
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBibWriterFinish(ctx, out.String())
}
func savedPOWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBibWriterRows(ctx, in, "records")
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	seen := map[[2]string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, bad
		}
		c, cok := savedBibWriterString(row["context"], false)
		id, iok := savedBibWriterString(row["id"], false)
		v, vok := savedBibWriterString(row["translation"], false)
		if !cok || !iok || !vok || id == "" || seen[[2]string{c, id}] {
			return nil, bad
		}
		seen[[2]string{c, id}] = true
		quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
		if c != "" {
			out.WriteString("msgctxt " + quote(c) + "\n")
		}
		out.WriteString("msgid " + quote(id) + "\nmsgstr " + quote(v) + "\n\n")
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedBibWriterFinish(ctx, out.String())
}
func savedMARCWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBibWriterRows(ctx, in, "records")
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []byte{}
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		leader, lok := row["leader"].(string)
		fields, fok := row["fields"].([]any)
		if !lok || !fok || len(leader) != 24 || leader[20:] != "4500" {
			return nil, bad
		}
		for _, c := range []byte(leader) {
			if c < 32 || c > 126 {
				return nil, bad
			}
		}
		for _, s := range []string{leader[:5], leader[12:17]} {
			for _, c := range s {
				if c < '0' || c > '9' {
					return nil, bad
				}
			}
		}
		if len(fields) > 8331 || total+len(fields) > 16384 {
			return nil, al.Reject(al.Limit)
		}
		total += len(fields)
		var directory strings.Builder
		payload := []byte{}
		for _, f := range fields {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			field, ok := f.(al.Inputs)
			if !ok || (len(field) != 2 && len(field) != 4) {
				return nil, bad
			}
			tag, tok := field["tag"].(string)
			s, sok := field["data_base64"].(string)
			if !tok || !sok || !savedBibWriterMARCtag.MatchString(tag) {
				return nil, bad
			}
			if len(s) > base64.StdEncoding.EncodedLen(9998) {
				return nil, al.Reject(al.Limit)
			}
			data, err := base64.StdEncoding.Strict().DecodeString(s)
			if err != nil || base64.StdEncoding.EncodeToString(data) != s {
				return nil, bad
			}
			if len(data) > 9998 {
				return nil, al.Reject(al.Limit)
			}
			for _, c := range data {
				if c == 0x1e || c == 0x1d {
					return nil, bad
				}
			}
			length := len(data) + 1
			offset := len(payload)
			if len(field) == 4 {
				n, nok := field["length"].(int64)
				p, pok := field["offset"].(int64)
				if !nok || !pok || n != int64(length) || p != int64(offset) {
					return nil, bad
				}
			}
			if offset+length > 99999 {
				return nil, al.Reject(al.Limit)
			}
			fmt.Fprintf(&directory, "%s%04d%05d", tag, length, offset)
			payload = append(payload, data...)
			payload = append(payload, 0x1e)
		}
		base := 24 + directory.Len() + 1
		length := base + len(payload) + 1
		if length > 99999 || len(out)+length > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
		leader = fmt.Sprintf("%05d%s%05d%s", length, leader[5:12], base, leader[17:])
		out = append(out, leader...)
		out = append(out, directory.String()...)
		out = append(out, 0x1e)
		out = append(out, payload...)
		out = append(out, 0x1d)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return base64.StdEncoding.EncodeToString(out), nil
}
func savedPLSWrite(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := savedBibWriterRows(ctx, in, "records")
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	var out strings.Builder
	out.WriteString("[playlist]\n")
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) < 2 || len(row) > 4 {
			return nil, bad
		}
		index, iok := row["index"].(int64)
		file, fok := savedBibWriterString(row["file"], true)
		if !iok || !fok || index != int64(i+1) || file == "" {
			return nil, bad
		}
		for k := range row {
			if k != "index" && k != "file" && k != "title" && k != "length" {
				return nil, bad
			}
		}
		suffix := strconv.FormatInt(index, 10)
		out.WriteString("File" + suffix + "=" + file + "\n")
		if raw, p := row["title"]; p {
			v, ok := savedBibWriterString(raw, true)
			if !ok {
				return nil, bad
			}
			out.WriteString("Title" + suffix + "=" + v + "\n")
		}
		if raw, p := row["length"]; p {
			n, ok := raw.(int64)
			if !ok || n < -1 {
				return nil, bad
			}
			out.WriteString("Length" + suffix + "=" + strconv.FormatInt(n, 10) + "\n")
		}
		if out.Len() > savedBibWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	fmt.Fprintf(&out, "NumberOfEntries=%d\nVersion=2\n", len(rows))
	return savedBibWriterFinish(ctx, out.String())
}
