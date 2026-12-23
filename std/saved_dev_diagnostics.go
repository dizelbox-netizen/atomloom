package std

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const sd605Bytes = 128 << 10
const sd605Rows = 512

func registerSavedDeveloperDiagnostics(r *al.Registry) error {
	for _, op := range []struct {
		name string
		fn   func(context.Context, string) (any, error)
	}{
		{"git.audit_saved_unified_hunks", auditSavedHunks},
		{"build.audit_saved_pip_freeze", auditSavedFreeze},
		{"build.audit_saved_ldd_lines", auditSavedLDD},
		{"api.audit_saved_graphql_envelope", auditSavedGraphQL},
		{"build.audit_saved_oci_index", auditSavedOCI},
		{"logs.audit_saved_statsd", auditSavedStatsD},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Object, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				s := in["text"].(string)
				if len(s) > sd605Bytes {
					return nil, al.Reject(al.Limit)
				}
				if !utf8.ValidString(s) {
					return bad()
				}
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				v, e := op.fn(ctx, s)
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				return v, e
			}}); e != nil {
			return e
		}
	}
	return nil
}

func sd605Lines(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(ls) > sd605Rows {
		return nil, al.Reject(al.Limit)
	}
	for i, line := range ls {
		ls[i] = strings.TrimSuffix(line, "\r")
	}
	return ls, nil
}
func sd605Label(s string, n int) bool {
	return len(s) > 0 && len(s) <= n && strings.IndexFunc(s, unicode.IsControl) < 0
}

var sd605Hunk = regexp.MustCompile(`^@@ -([0-9]+)(,([0-9]+))? \+([0-9]+)(,([0-9]+))? @@(?: .*)?$`)

func auditSavedHunks(ctx context.Context, s string) (any, error) {
	ls, e := sd605Lines(s)
	if e != nil {
		return nil, e
	}
	badRows := []any{}
	var hunks, added, removed, unchanged int64
	start := -1
	var old, new, seenOld, seenNew int64
	closeHunk := func() {
		if start >= 0 && (old != seenOld || new != seenNew) {
			badRows = append(badRows, int64(start))
		}
	}
	for i, line := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if m := sd605Hunk.FindStringSubmatch(line); m != nil {
			closeHunk()
			for _, j := range []int{1, 4} {
				if _, e := strconv.ParseInt(m[j], 10, 64); e != nil {
					return bad()
				}
			}
			old, new = 1, 1
			if m[3] != "" {
				old, e = strconv.ParseInt(m[3], 10, 64)
				if e != nil {
					return bad()
				}
			}
			if m[6] != "" {
				new, e = strconv.ParseInt(m[6], 10, 64)
				if e != nil {
					return bad()
				}
			}
			if m[1] == "0" && old != 0 || m[4] == "0" && new != 0 {
				return bad()
			}
			start = i
			seenOld, seenNew = 0, 0
			hunks++
			continue
		}
		if start < 0 || len(line) == 0 {
			return bad()
		}
		switch line[0] {
		case ' ':
			unchanged++
			seenOld++
			seenNew++
		case '+':
			added++
			seenNew++
		case '-':
			removed++
			seenOld++
		default:
			return bad()
		}
	}
	closeHunk()
	return al.Inputs{"hunks": hunks, "added": added, "removed": removed, "context": unchanged, "count_mismatch_line_ordinals": badRows}, nil
}

var sd605Freeze = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{0,127})==([A-Za-z0-9][A-Za-z0-9.!+_-]{0,127})$`)
var sd605Collapse = regexp.MustCompile(`[-_.]+`)

func auditSavedFreeze(ctx context.Context, s string) (any, error) {
	ls, e := sd605Lines(s)
	if e != nil {
		return nil, e
	}
	all := map[string]map[string]bool{}
	dup, conflict := []any{}, []any{}
	for i, line := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := sd605Freeze.FindStringSubmatch(line)
		if m == nil || strings.HasSuffix(m[1], "-") || strings.HasSuffix(m[1], "_") || strings.HasSuffix(m[1], ".") {
			return bad()
		}
		k := sd605Collapse.ReplaceAllString(strings.ToLower(m[1]), "-")
		versions := all[k]
		if versions == nil {
			versions = map[string]bool{}
			all[k] = versions
		} else if versions[m[2]] {
			dup = append(dup, int64(i))
		} else {
			conflict = append(conflict, int64(i))
		}
		versions[m[2]] = true
	}
	return al.Inputs{"unique_packages": int64(len(all)), "duplicate_ordinals": dup, "conflict_ordinals": conflict}, nil
}

var sd605LDD = regexp.MustCompile(`^([^[:space:]]+) => (not found|/[^\r\n]+ \(0x[0-9a-fA-F]+\))$`)

func auditSavedLDD(ctx context.Context, s string) (any, error) {
	ls, e := sd605Lines(s)
	if e != nil {
		return nil, e
	}
	ids := map[string]bool{}
	missing, dup := []any{}, []any{}
	for i, line := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line = strings.Trim(line, " \t")
		m := sd605LDD.FindStringSubmatch(line)
		if m == nil || !sd605Label(line, 4096) {
			return bad()
		}
		if ids[m[1]] {
			dup = append(dup, int64(i))
		}
		ids[m[1]] = true
		if m[2] == "not found" {
			missing = append(missing, int64(i))
		}
	}
	return al.Inputs{"rows": int64(len(ls)), "missing_ordinals": missing, "duplicate_ordinals": dup}, nil
}

func auditSavedGraphQL(ctx context.Context, s string) (any, error) {
	raw, e := al.Decode([]byte(s))
	if e != nil {
		return nil, e
	}
	obj, ok := raw.(al.Inputs)
	data, d := obj["data"]
	errors, has := obj["errors"]
	if !ok || !d && !has || len(obj) > 3 {
		return bad()
	}
	for k := range obj {
		if k != "data" && k != "errors" && k != "extensions" {
			return bad()
		}
	}
	if x, has := obj["extensions"]; has {
		if _, ok := x.(al.Inputs); !ok {
			return bad()
		}
	}
	if d && data != nil {
		if _, ok := data.(al.Inputs); !ok {
			return bad()
		}
	}
	var count, withPaths int64
	if has {
		rows, ok := errors.([]any)
		if !ok || len(rows) == 0 {
			return bad()
		}
		if len(rows) > sd605Rows {
			return nil, al.Reject(al.Limit)
		}
		count = int64(len(rows))
		for _, row := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := row.(al.Inputs)
			m, good := r["message"].(string)
			if !ok || !good || m == "" {
				return bad()
			}
			if x, has := r["path"]; has {
				path, ok := x.([]any)
				if !ok || len(path) == 0 || len(path) > 64 {
					return bad()
				}
				for _, part := range path {
					switch v := part.(type) {
					case string:
						if !sd605Label(v, 512) {
							return bad()
						}
					case int64:
						if v < 0 {
							return bad()
						}
					default:
						return bad()
					}
				}
				withPaths++
			}
		}
	}
	return al.Inputs{"data_present": d, "data_is_null": d && data == nil, "errors": count, "errors_with_path": withPaths}, nil
}

var sd605OCIDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func auditSavedOCI(ctx context.Context, s string) (any, error) {
	raw, e := al.Decode([]byte(s))
	if e != nil {
		return nil, e
	}
	obj, ok := raw.(al.Inputs)
	rows, list := obj["manifests"].([]any)
	if !ok || obj["schemaVersion"] != int64(2) || !list {
		return bad()
	}
	if len(rows) > sd605Rows {
		return nil, al.Reject(al.Limit)
	}
	type key struct{ os, arch, variant string }
	seen := map[key]bool{}
	missing, duplicate := []any{}, []any{}
	var bytes int64
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		digest, d := row["digest"].(string)
		size, b := row["size"].(int64)
		media, m := row["mediaType"].(string)
		if !ok || !d || !sd605OCIDigest.MatchString(digest) || !b || size < 0 || !m || !sd605Label(media, 256) {
			return bad()
		}
		if size > math.MaxInt64-bytes {
			return nil, al.Reject(al.Limit)
		}
		bytes += size
		p, has := row["platform"]
		if !has {
			missing = append(missing, int64(i))
			continue
		}
		platform, ok := p.(al.Inputs)
		os, a := platform["os"].(string)
		arch, c := platform["architecture"].(string)
		if !ok || !a || !c || !sd605Label(os, 128) || !sd605Label(arch, 128) {
			return bad()
		}
		variant := ""
		if x, set := platform["variant"]; set {
			variant, ok = x.(string)
			if !ok || !sd605Label(variant, 128) {
				return bad()
			}
		}
		k := key{os, arch, variant}
		if seen[k] {
			duplicate = append(duplicate, int64(i))
		}
		seen[k] = true
	}
	return al.Inputs{"descriptors": int64(len(rows)), "declared_bytes": bytes, "missing_platform_ordinals": missing, "repeat_platform_ordinals": duplicate}, nil
}

var sd605Metric = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
var sd605Decimal = regexp.MustCompile(`^[+-]?[0-9]{1,18}(?:\.[0-9]{1,9})?$`)
var sd605Rate = regexp.MustCompile(`^(?:0\.[0-9]{1,9}|1(?:\.0{1,9})?)$`)

func auditSavedStatsD(ctx context.Context, s string) (any, error) {
	ls, e := sd605Lines(s)
	if e != nil {
		return nil, e
	}
	counts := map[string]int64{"c": 0, "g": 0, "ms": 0, "s": 0}
	var sampled int64
	for _, line := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, contents, ok := strings.Cut(line, ":")
		if !ok || !sd605Metric.MatchString(key) || len(contents) > 512 {
			return bad()
		}
		parts := strings.Split(contents, "|")
		if len(parts) < 2 || len(parts) > 3 {
			return bad()
		}
		value, kind := parts[0], parts[1]
		if _, ok := counts[kind]; !ok {
			return bad()
		}
		if kind == "s" {
			if !sd605Label(value, 256) {
				return bad()
			}
		} else if !sd605Decimal.MatchString(value) || kind == "ms" && strings.HasPrefix(value, "-") {
			return bad()
		}
		if len(parts) == 3 {
			rate, ok := strings.CutPrefix(parts[2], "@")
			if !ok || kind != "c" || !sd605Rate.MatchString(rate) || strings.Trim(rate, "0.") == "" {
				return bad()
			}
			sampled++
		}
		counts[kind]++
	}
	return al.Inputs{"counters": counts["c"], "gauges": counts["g"], "timers": counts["ms"], "sets": counts["s"], "sampled_counters": sampled}, nil
}
