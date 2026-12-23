package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type artifactRowParser func(string) (al.Inputs, error)

func registerSavedArtifactRows(r *al.Registry) error {
	for _, x := range []struct {
		name, header string
		parse        artifactRowParser
	}{
		{"build.decode_saved_berkeley_size", "text data bss dec hex filename", artifactSize},
		{"build.decode_saved_stack_usage", "", artifactStack},
		{"build.decode_saved_posix_nm", "", artifactNM},
		{"git.decode_saved_numstat", "", artifactNumstat},
		{"git.decode_saved_name_status", "", artifactNameStatus},
		{"git.decode_saved_ls_tree", "", artifactLSTree},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			s := in["text"].(string)
			if len(s) > 128<<10 {
				return nil, al.Reject(al.Limit)
			}
			if !utf8.ValidString(s) {
				return bad()
			}
			if s == "" && x.header == "" {
				return []any{}, nil
			}
			lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
			if len(lines) > 513 {
				return nil, al.Reject(al.Limit)
			}
			rows := []any{}
			for n, line := range lines {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if strings.HasSuffix(line, "\r") && (n < len(lines)-1 || strings.HasSuffix(s, "\n")) {
					line = strings.TrimSuffix(line, "\r")
				}
				if len(line) > 8192 {
					return nil, al.Reject(al.Limit)
				}
				if line == "" || strings.IndexFunc(line, func(c rune) bool { return c != '\t' && unicode.IsControl(c) }) >= 0 {
					return bad()
				}
				if n == 0 && x.header != "" {
					if strings.Join(artifactFields(line), " ") != x.header {
						return bad()
					}
					continue
				}
				if len(rows) == 512 {
					return nil, al.Reject(al.Limit)
				}
				row, e := x.parse(line)
				if e != nil {
					return nil, e
				}
				row["ordinal"] = int64(len(rows))
				rows = append(rows, row)
			}
			return rows, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func artifactFields(s string) []string {
	return strings.FieldsFunc(s, func(c rune) bool { return c == ' ' || c == '\t' })
}
func artifactInt(s string, base int) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool {
		return !(c >= '0' && c <= '9' || base == 16 && (c >= 'A' && c <= 'F' || c >= 'a' && c <= 'f'))
	}) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseUint(s, base, 63)
	return int64(n), e == nil
}
func artifactSize(s string) (al.Inputs, error) {
	f := artifactFields(s)
	if len(f) != 6 {
		return nil, al.Reject(al.Invalid)
	}
	a, aok := artifactInt(f[0], 10)
	b, bok := artifactInt(f[1], 10)
	c, cok := artifactInt(f[2], 10)
	d, dok := artifactInt(f[3], 10)
	h, hok := artifactInt(f[4], 16)
	if !aok || !bok || !cok || !dok || !hok || h != d || a > d || b > d-a || c != d-a-b {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"text_bytes": a, "data_bytes": b, "bss_bytes": c, "total_bytes": d}, nil
}

var artifactStackPrefix = regexp.MustCompile(`^.+:([0-9]+):([0-9]+):[^:]+$`)

func artifactStack(s string) (al.Inputs, error) {
	f := strings.Split(s, "\t")
	if len(f) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	m := artifactStackPrefix.FindStringSubmatch(f[0])
	if m == nil {
		return nil, al.Reject(al.Invalid)
	}
	line, lok := artifactInt(m[1], 10)
	col, cok := artifactInt(m[2], 10)
	bytes, bok := artifactInt(f[1], 10)
	if !lok || !cok || !bok || line == 0 || col == 0 {
		return nil, al.Reject(al.Invalid)
	}
	switch f[2] {
	case "static", "dynamic", "dynamic,bounded":
	default:
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"source_line": line, "source_column": col, "bytes": bytes, "kind": f[2]}, nil
}
func artifactNM(s string) (al.Inputs, error) {
	f := artifactFields(s)
	if len(f) < 2 || len(f) > 4 || len(f[1]) != 1 || !strings.Contains("ABCDGIRSTUVWabcdgirstuvw?", f[1]) {
		return nil, al.Reject(al.Invalid)
	}
	var address, size any
	if len(f) >= 3 {
		n, ok := artifactInt(f[2], 16)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		address = n
	}
	if len(f) == 4 {
		n, ok := artifactInt(f[3], 16)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		size = n
	}
	return al.Inputs{"type": f[1], "address": address, "size_bytes": size}, nil
}
func artifactPathOK(s string) bool { return s != "" && s[0] != '"' && !strings.Contains(s, " => ") }
func artifactNumstat(s string) (al.Inputs, error) {
	f := strings.Split(s, "\t")
	if len(f) != 3 || !artifactPathOK(f[2]) {
		return nil, al.Reject(al.Invalid)
	}
	if f[0] == "-" && f[1] == "-" {
		return al.Inputs{"binary": true, "added": nil, "deleted": nil}, nil
	}
	a, aok := artifactInt(f[0], 10)
	d, dok := artifactInt(f[1], 10)
	if !aok || !dok {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"binary": false, "added": a, "deleted": d}, nil
}
func artifactNameStatus(s string) (al.Inputs, error) {
	f := strings.Split(s, "\t")
	k := f[0]
	if k == "" || !strings.Contains("ACDMRTUXB", k[:1]) {
		return nil, al.Reject(al.Invalid)
	}
	var score any
	if k[0] == 'R' || k[0] == 'C' || (k[0] == 'M' && len(k) > 1) {
		if len(k) < 2 || len(k) > 4 {
			return nil, al.Reject(al.Invalid)
		}
		n, ok := artifactInt(k[1:], 10)
		if !ok || n > 100 {
			return nil, al.Reject(al.Invalid)
		}
		score = n
	} else if len(k) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	want := 2
	if k[0] == 'R' || k[0] == 'C' {
		want = 3
	}
	if len(f) != want {
		return nil, al.Reject(al.Invalid)
	}
	for _, path := range f[1:] {
		if !artifactPathOK(path) {
			return nil, al.Reject(al.Invalid)
		}
	}
	return al.Inputs{"status": k[:1], "score_percent": score, "path_count": int64(want - 1)}, nil
}
func artifactLSTree(s string) (al.Inputs, error) {
	f := strings.Split(s, "\t")
	if len(f) != 2 || !artifactPathOK(f[1]) {
		return nil, al.Reject(al.Invalid)
	}
	a := strings.Split(f[0], " ")
	if len(a) != 3 || (len(a[2]) != 40 && len(a[2]) != 64) || strings.IndexFunc(a[2], func(c rune) bool { return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') }) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	switch a[0] + " " + a[1] {
	case "100644 blob", "100755 blob", "120000 blob", "040000 tree", "160000 commit":
	default:
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"mode": a[0], "object_kind": a[1]}, nil
}
