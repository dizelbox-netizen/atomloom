package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func registerSavedCIMeasurements(r *al.Registry) error {
	for _, op := range []struct {
		name string
		kind al.Kind
		fn   func([]string) (any, error)
	}{
		{"test.decode_saved_ctest_progress", al.Records, decodeSavedCTest},
		{"test.decode_saved_libtest_rows", al.Records, decodeSavedLibtest},
		{"build.decode_saved_eslint_compact", al.Records, decodeSavedESLintCompact},
		{"build.decode_saved_mypy_summary", al.Object, decodeSavedMypySummary},
		{"build.decode_saved_lcov_lines", al.Records, decodeSavedLCOVLines},
		{"logs.decode_saved_docker_json_metadata", al.Records, decodeSavedDockerJSONMetadata},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s := in["text"].(string)
			if len(s) > 64<<10 {
				return nil, al.Reject(al.Limit)
			}
			if !utf8.ValidString(s) {
				return bad()
			}
			if s == "" {
				return op.fn(nil)
			}
			lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
			if len(lines) > 512 {
				return nil, al.Reject(al.Limit)
			}
			for i, l := range lines {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if i < len(lines)-1 || strings.HasSuffix(s, "\n") {
					l = strings.TrimSuffix(l, "\r")
				}
				if len(l) > 4096 {
					return nil, al.Reject(al.Limit)
				}
				if strings.TrimSpace(l) == "" || strings.IndexFunc(l, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) >= 0 {
					return bad()
				}
				lines[i] = l
			}
			out, e := op.fn(lines)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return out, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func ciUnsigned(s string) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}
func ciMilliseconds(s string) (int64, bool) {
	a, b, ok := strings.Cut(s, ".")
	if a == "" || len(b) > 3 || ok && b == "" {
		return 0, false
	}
	return ciUnsigned(a + b + strings.Repeat("0", 3-len(b)))
}

var ciCTest = regexp.MustCompile(`^\s*([0-9]+)/([0-9]+) Test +#([0-9]+): .+? \.{2,}\s*(Passed|\*\*\*Failed|\*\*\*Not Run|\*\*\*Timeout)\s+([0-9]+(?:\.[0-9]+)?) sec\s*$`)

func decodeSavedCTest(lines []string) (any, error) {
	out := []any{}
	seen := map[int64]bool{}
	var previous, total int64
	for i, l := range lines {
		m := ciCTest.FindStringSubmatch(l)
		if m == nil {
			return bad()
		}
		pos, a := ciUnsigned(m[1])
		n, b := ciUnsigned(m[2])
		id, c := ciUnsigned(m[3])
		ms, d := ciMilliseconds(m[5])
		if !a || !b || !c || !d || pos <= previous || pos > n || id == 0 || seen[id] || i > 0 && n != total {
			return bad()
		}
		seen[id] = true
		previous, total = pos, n
		status := map[string]string{"Passed": "passed", "***Failed": "failed", "***Not Run": "not_run", "***Timeout": "timeout"}[m[4]]
		out = append(out, al.Inputs{"ordinal": int64(i), "position": pos, "total": n, "status": status, "duration_milliseconds": ms})
	}
	return out, nil
}

var ciLibtest = regexp.MustCompile(`^test ([^[:space:]]+) \.\.\. (ok|FAILED|ignored)(?:, (.*))?$`)

func decodeSavedLibtest(lines []string) (any, error) {
	out := []any{}
	seen := map[string]bool{}
	for i, l := range lines {
		m := ciLibtest.FindStringSubmatch(l)
		if m == nil || seen[m[1]] || m[3] != "" && m[2] != "ignored" || strings.HasSuffix(l, ", ") {
			return bad()
		}
		seen[m[1]] = true
		out = append(out, al.Inputs{"ordinal": int64(i), "status": map[string]string{"ok": "passed", "FAILED": "failed", "ignored": "ignored"}[m[2]]})
	}
	return out, nil
}

var ciESLint = regexp.MustCompile(`^.+: line ([0-9]+), col ([0-9]+), (Error|Warning) - .+ \([A-Za-z0-9_@/.-]+\)$`)

func decodeSavedESLintCompact(lines []string) (any, error) {
	out := []any{}
	for i, l := range lines {
		m := ciESLint.FindStringSubmatch(l)
		if m == nil {
			return bad()
		}
		line, a := ciUnsigned(m[1])
		col, b := ciUnsigned(m[2])
		if !a || !b || line == 0 || col == 0 {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "line": line, "column": col, "severity": strings.ToLower(m[3])})
	}
	return out, nil
}

var ciMypyOK = regexp.MustCompile(`^Success: no issues found in ([0-9]+) source files?$`)
var ciMypyFail = regexp.MustCompile(`^Found ([0-9]+) errors? in ([0-9]+) files? \(checked ([0-9]+) source files?\)$`)

func decodeSavedMypySummary(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	if m := ciMypyOK.FindStringSubmatch(lines[0]); m != nil {
		n, ok := ciUnsigned(m[1])
		if !ok {
			return bad()
		}
		return al.Inputs{"errors": int64(0), "files_with_errors": int64(0), "checked_source_files": n}, nil
	}
	m := ciMypyFail.FindStringSubmatch(lines[0])
	if m == nil {
		return bad()
	}
	n, a := ciUnsigned(m[1])
	f, b := ciUnsigned(m[2])
	t, c := ciUnsigned(m[3])
	if !a || !b || !c || f == 0 || f > t || n < f {
		return bad()
	}
	return al.Inputs{"errors": n, "files_with_errors": f, "checked_source_files": t}, nil
}
func decodeSavedLCOVLines(lines []string) (any, error) {
	out := []any{}
	open := false
	source := int64(-1)
	total, hit := int64(0), int64(0)
	var lf, lh *int64
	seenSources := map[string]bool{}
	seenLines := map[int64]bool{}
	for _, l := range lines {
		k, v, col := strings.Cut(l, ":")
		switch {
		case col && k == "SF":
			if open || strings.TrimSpace(v) == "" || seenSources[v] {
				return bad()
			}
			open = true
			source++
			total, hit = 0, 0
			lf, lh = nil, nil
			seenLines = map[int64]bool{}
			seenSources[v] = true
		case col && k == "DA":
			if !open || lf != nil || lh != nil {
				return bad()
			}
			pos, count, comma := strings.Cut(v, ",")
			n, a := ciUnsigned(pos)
			c, b := ciUnsigned(count)
			if !comma || !a || !b || n == 0 || seenLines[n] {
				return bad()
			}
			seenLines[n] = true
			total++
			if c > 0 {
				hit++
			}
			out = append(out, al.Inputs{"source_ordinal": source, "line": n, "hits": c})
		case col && (k == "LF" || k == "LH"):
			if !open {
				return bad()
			}
			n, ok := ciUnsigned(v)
			if !ok {
				return bad()
			}
			if k == "LF" {
				if lf != nil {
					return bad()
				}
				lf = &n
			} else {
				if lh != nil {
					return bad()
				}
				lh = &n
			}
		case l == "end_of_record":
			if !open || lf != nil && *lf != total || lh != nil && *lh != hit {
				return bad()
			}
			open = false
		default:
			return bad()
		}
	}
	if open {
		return bad()
	}
	return out, nil
}

var ciDockerTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?Z$`)

func decodeSavedDockerJSONMetadata(lines []string) (any, error) {
	out := []any{}
	for i, l := range lines {
		v, e := al.Decode([]byte(l))
		if e != nil {
			return nil, e
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 3 {
			return bad()
		}
		log, a := row["log"].(string)
		ts, b := row["time"].(string)
		stream, c := row["stream"].(string)
		if !a || !b || !c || stream != "stdout" && stream != "stderr" || !ciDockerTime.MatchString(ts) || !utf8.ValidString(log) || strings.ContainsRune(log, utf8.RuneError) {
			return bad()
		}
		t, e := time.Parse(time.RFC3339Nano, ts)
		if e != nil || t.Year() < 1 {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "time_utc": t.Format(time.RFC3339Nano), "stream": stream, "log_utf8_bytes": int64(len(log))})
	}
	return out, nil
}
