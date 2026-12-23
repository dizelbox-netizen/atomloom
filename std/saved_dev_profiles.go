package std

import (
	"context"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedDeveloperProfiles(r *al.Registry) error {
	for _, op := range []struct {
		name string
		run  func([]string) (any, error)
	}{
		{"build.decode_saved_ninja_log", devNinja},
		{"config.audit_saved_hosts_table", devHosts},
		{"config.audit_saved_fstab", devFstab},
		{"build.audit_saved_c_preprocessor_definitions", devMacros},
		{"git.decode_saved_shortstat", devShortstat},
		{"test.decode_saved_unittest_summary", devUnittest},
	} {
		fn := op.run
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			s := in["text"].(string)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(s) > 128<<10 {
				return nil, al.Reject(al.Limit)
			}
			if !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
				return bad()
			}
			lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
			if len(lines) > 512 {
				return nil, al.Reject(al.Limit)
			}
			for _, line := range lines {
				if len(line) > 4096 {
					return nil, al.Reject(al.Limit)
				}
			}
			v, e := fn(lines)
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

func devNonneg(s string) (int64, bool) {
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && n >= 0 && strconv.FormatInt(n, 10) == s
}
func devNinja(lines []string) (any, error) {
	if lines[0] != "# ninja log v5" {
		return bad()
	}
	rows := []any{}
	for i, line := range lines[1:] {
		p := strings.Split(line, "\t")
		if len(p) != 5 || p[3] == "" || !devHex.MatchString(p[4]) {
			return bad()
		}
		start, a := devNonneg(p[0])
		end, b := devNonneg(p[1])
		_, c := devNonneg(p[2])
		if !a || !b || !c || end < start {
			return bad()
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "start_ms": start, "end_ms": end, "duration_ms": end - start})
	}
	return al.Inputs{"entries": rows}, nil
}

var devHex = regexp.MustCompile("^[0-9a-f]{1,16}$")
var devHostname = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,252}$")

func devHosts(lines []string) (any, error) {
	type seenType struct {
		addr netip.Addr
		line int64
	}
	seen := map[string]seenType{}
	matches := []any{}
	var count int64
	for i, line := range lines {
		s, _, _ := strings.Cut(line, "#")
		p := strings.Fields(s)
		if len(p) == 0 {
			continue
		}
		if len(p) < 2 || len(p) > 65 {
			return bad()
		}
		a, e := netip.ParseAddr(p[0])
		if e != nil || a.Zone() != "" {
			return bad()
		}
		for _, alias := range p[1:] {
			if !devHostname.MatchString(alias) {
				return bad()
			}
			k := strings.ToLower(alias)
			prev, ok := seen[k]
			if ok {
				matches = append(matches, al.Inputs{"first_line": prev.line, "line": int64(i + 1), "same_address": prev.addr == a})
			} else {
				seen[k] = seenType{a, int64(i + 1)}
			}
			count++
			if count > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return al.Inputs{"alias_count": count, "repeated_aliases": matches}, nil
}
func devFstab(lines []string) (any, error) {
	seen := map[string]int64{}
	dups := []any{}
	var count int64
	for i, line := range lines {
		s, _, _ := strings.Cut(line, "#")
		p := strings.Fields(s)
		if len(p) == 0 {
			continue
		}
		if len(p) != 6 || strings.ContainsAny(p[1], "\\") || (!strings.HasPrefix(p[1], "/") && p[1] != "none") {
			return bad()
		}
		dump, a := devNonneg(p[4])
		pass, b := devNonneg(p[5])
		if !a || !b || dump > 1 || pass > 2 {
			return bad()
		}
		if p[1] != "none" {
			if first, ok := seen[p[1]]; ok {
				dups = append(dups, al.Inputs{"first_line": first, "line": int64(i + 1)})
			} else {
				seen[p[1]] = int64(i + 1)
			}
		}
		count++
	}
	return al.Inputs{"entry_count": count, "repeated_mounts": dups}, nil
}

var devMacro = regexp.MustCompile(`^#define ([A-Za-z_][A-Za-z0-9_]*)(\(([^()]*)\))?(?:[ \t](.*))?$`)
var devMacroParam = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func devMacros(lines []string) (any, error) {
	seen := map[string]int64{}
	rows := []any{}
	dups := []any{}
	if len(lines) == 1 && lines[0] == "" {
		return al.Inputs{"definitions": rows, "redefinitions": dups}, nil
	}
	for i, line := range lines {
		m := devMacro.FindStringSubmatch(line)
		if m == nil || strings.HasSuffix(line, "\\") {
			return bad()
		}
		var arity int64
		variadic := false
		if m[2] != "" && m[3] != "" {
			ps := strings.Split(m[3], ",")
			if len(ps) > 64 {
				return nil, al.Reject(al.Limit)
			}
			used := map[string]bool{}
			for j, p := range ps {
				p = strings.TrimSpace(p)
				if p == "..." && j == len(ps)-1 {
					variadic = true
					continue
				}
				if !devMacroParam.MatchString(p) || used[p] {
					return bad()
				}
				used[p] = true
				arity++
			}
		}
		rows = append(rows, al.Inputs{"line": int64(i + 1), "function_like": m[2] != "", "fixed_arity": arity, "variadic": variadic})
		if first, ok := seen[m[1]]; ok {
			dups = append(dups, al.Inputs{"first_line": first, "line": int64(i + 1)})
		} else {
			seen[m[1]] = int64(i + 1)
		}
	}
	return al.Inputs{"definitions": rows, "redefinitions": dups}, nil
}

var devShort = regexp.MustCompile(`^ ?([0-9]+) files? changed(?:, ([0-9]+) insertions?\(\+\))?(?:, ([0-9]+) deletions?\(-\))?$`)

func devShortstat(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	m := devShort.FindStringSubmatch(lines[0])
	if m == nil {
		return bad()
	}
	out := al.Inputs{}
	for i, k := range []string{"files_changed", "insertions", "deletions"} {
		var n int64
		if m[i+1] != "" {
			var ok bool
			n, ok = devNonneg(m[i+1])
			if !ok {
				return bad()
			}
		}
		out[k] = n
	}
	return out, nil
}

var devRan = regexp.MustCompile(`^Ran ([0-9]+) tests? in ([0-9]+)(?:\.([0-9]{1,9}))?s$`)
var devOutcome = regexp.MustCompile(`^(OK|FAILED)(?: \(([^()]*)\))?$`)

func devUnittest(lines []string) (any, error) {
	if len(lines) != 3 || lines[1] != "" {
		return bad()
	}
	m := devRan.FindStringSubmatch(lines[0])
	o := devOutcome.FindStringSubmatch(lines[2])
	if m == nil || o == nil {
		return bad()
	}
	n, ok := devNonneg(m[1])
	if !ok {
		return bad()
	}
	sec, ok := devNonneg(m[2])
	if !ok || sec > 9223372036 {
		return bad()
	}
	frac := m[3] + strings.Repeat("0", 9-len(m[3]))
	ns, e := strconv.ParseInt(frac, 10, 64)
	if e != nil || sec == 9223372036 && ns > 854775807 {
		return bad()
	}
	counts := al.Inputs{"failures": int64(0), "errors": int64(0), "skipped": int64(0), "expected failures": int64(0), "unexpected successes": int64(0)}
	seen := map[string]bool{}
	var total int64
	if o[2] != "" {
		for _, part := range strings.Split(o[2], ", ") {
			k, val, ok := strings.Cut(part, "=")
			v, valid := devNonneg(val)
			if !ok || !valid || v == 0 || seen[k] || counts[k] == nil || v > n-total {
				return bad()
			}
			counts[k] = v
			seen[k] = true
			total += v
		}
	}
	success := counts["failures"].(int64) == 0 && counts["errors"].(int64) == 0 && counts["unexpected successes"].(int64) == 0
	if success != (o[1] == "OK") {
		return bad()
	}
	return al.Inputs{"tests": n, "duration_ns": sec*1000000000 + ns, "ok": success, "outcome_counts": counts}, nil
}
