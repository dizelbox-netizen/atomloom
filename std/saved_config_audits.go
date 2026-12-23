package std

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const configAuditBytes = 128 << 10
const configAuditRows = 512

func registerSavedConfigAudits(r *al.Registry) error {
	text := al.Ports{"text": al.String}
	for _, op := range []struct {
		name string
		in   al.Ports
		fn   func(context.Context, []string, al.Inputs) (any, error)
	}{
		{"git.audit_saved_ignore_rules", text, auditSavedIgnoreRules},
		{"build.audit_saved_dockerfile_stages", text, auditSavedDockerStages},
		{"config.audit_saved_cron_table", text, auditSavedCron},
		{"config.audit_saved_java_properties", text, auditSavedJavaProperties},
		{"build.audit_saved_tsc_diagnostics", text, auditSavedTSC},
		{"config.audit_saved_systemd_unit", al.Ports{"text": al.String, "singleton_keys": al.Array}, auditSavedSystemd},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: al.Object, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				s := in["text"].(string)
				if len(s) > configAuditBytes {
					return nil, al.Reject(al.Limit)
				}
				if !utf8.ValidString(s) {
					return bad()
				}
				var lines []string
				if len(s) != 0 {
					lines = strings.Split(strings.TrimSuffix(s, "\n"), "\n")
				}
				if len(lines) > configAuditRows {
					return nil, al.Reject(al.Limit)
				}
				for i, l := range lines {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					l = strings.TrimSuffix(l, "\r")
					if len(l) > 8192 {
						return nil, al.Reject(al.Limit)
					}
					if strings.IndexFunc(l, func(c rune) bool { return c != '\t' && unicode.IsControl(c) }) >= 0 {
						return bad()
					}
					lines[i] = l
				}
				v, e := op.fn(ctx, lines, in)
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

func configEscaped(s string, at int) bool {
	n := 0
	for j := at - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}
func auditSavedIgnoreRules(_ context.Context, lines []string, _ al.Inputs) (any, error) {
	negative, absolute, directory, escaped := []any{}, []any{}, []any{}, []any{}
	var count int64
	for i, s := range lines {
		if s == "" || s[0] == '#' {
			continue
		}
		for len(s) > 0 && s[len(s)-1] == ' ' && !configEscaped(s, len(s)-1) {
			s = s[:len(s)-1]
		}
		if s == "" {
			continue
		}
		n := int64(i)
		count++
		if strings.HasPrefix(s, `\!`) || strings.HasPrefix(s, `\#`) {
			escaped = append(escaped, n)
		}
		if s[0] == '!' {
			negative = append(negative, n)
			s = s[1:]
		}
		if s == "" || configEscaped(s, len(s)) {
			return bad()
		}
		if s[0] == '/' {
			absolute = append(absolute, n)
		}
		if strings.HasSuffix(s, "/") && !configEscaped(s, len(s)-1) {
			directory = append(directory, n)
		}
	}
	return al.Inputs{"rules": count, "negation_ordinals": negative, "root_anchor_ordinals": absolute, "directory_ordinals": directory, "escaped_prefix_ordinals": escaped}, nil
}

var configStageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

func auditSavedDockerStages(_ context.Context, lines []string, _ al.Inputs) (any, error) {
	stages := []any{}
	duplicate := []any{}
	aliases := map[string]bool{}
	var stage al.Inputs
	var globals int64
	for i, raw := range lines {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "#") {
			lower := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "#")))
			if strings.HasPrefix(lower, "escape=") || strings.HasPrefix(lower, "syntax=") {
				return bad()
			}
			continue
		}
		if strings.HasSuffix(s, "\\") || strings.Contains(s, "<<") {
			return bad()
		}
		words := strings.Fields(s)
		if len(words) < 2 {
			return bad()
		}
		op := strings.ToUpper(words[0])
		if op == "FROM" {
			j := 1
			if strings.HasPrefix(words[j], "--platform=") {
				if words[j] == "--platform=" {
					return bad()
				}
				j++
			}
			if len(words) != j+1 && len(words) != j+3 {
				return bad()
			}
			if strings.HasPrefix(words[j], "-") {
				return bad()
			}
			if len(words) == j+3 {
				if !strings.EqualFold(words[j+1], "as") || !configStageName.MatchString(words[j+2]) {
					return bad()
				}
				alias := strings.ToLower(words[j+2])
				if aliases[alias] {
					duplicate = append(duplicate, int64(i))
				}
				aliases[alias] = true
			}
			stage = al.Inputs{"from_line": int64(i), "instructions": int64(0)}
			stages = append(stages, stage)
			continue
		}
		if stage == nil {
			if op != "ARG" {
				return bad()
			}
			globals++
			continue
		}
		switch op {
		case "ADD", "ARG", "CMD", "COPY", "ENTRYPOINT", "ENV", "EXPOSE", "HEALTHCHECK", "LABEL", "ONBUILD", "RUN", "SHELL", "STOPSIGNAL", "USER", "VOLUME", "WORKDIR":
			stage["instructions"] = stage["instructions"].(int64) + 1
		default:
			return bad()
		}
	}
	if len(stages) == 0 {
		return bad()
	}
	return al.Inputs{"global_args": globals, "stages": stages, "duplicate_alias_ordinals": duplicate}, nil
}

var configAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*[ \t]*=`)

func cronNum(s string, low, high int) bool {
	if len(s) == 0 || len(s) > 2 {
		return false
	}
	n, e := strconv.Atoi(s)
	if e != nil || n < low || n > high {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func cronField(s string, low, high int) bool {
	for _, part := range strings.Split(s, ",") {
		body, step, has := strings.Cut(part, "/")
		if has && !cronNum(step, 1, high-low+1) {
			return false
		}
		if body == "*" {
			continue
		}
		x, y, interval := strings.Cut(body, "-")
		if !cronNum(x, low, high) {
			return false
		}
		if interval {
			if !cronNum(y, low, high) {
				return false
			}
			a, _ := strconv.Atoi(x)
			b, _ := strconv.Atoi(y)
			if a > b {
				return false
			}
		} else if has {
			return false
		}
	}
	return true
}
func auditSavedCron(_ context.Context, lines []string, _ al.Inputs) (any, error) {
	rows, steps := []any{}, []any{}
	var env int64
	lows := [5]int{0, 0, 1, 1, 0}
	highs := [5]int{59, 23, 31, 12, 7}
	for i, raw := range lines {
		s := strings.TrimSpace(raw)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if configAssign.MatchString(s) {
			env++
			continue
		}
		words := strings.Fields(s)
		if len(words) < 6 {
			return bad()
		}
		step := false
		for j := 0; j < 5; j++ {
			if !cronField(words[j], lows[j], highs[j]) {
				return bad()
			}
			step = step || strings.Contains(words[j], "/")
		}
		rows = append(rows, int64(i))
		if step {
			steps = append(steps, int64(i))
		}
	}
	return al.Inputs{"environment_assignments": env, "job_ordinals": rows, "stepped_job_ordinals": steps}, nil
}

func javaLiteralKey(line string) (string, bool, bool) {
	s := strings.TrimLeft(line, " \t")
	var key strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '=' || c == ':' || c == ' ' || c == '\t' {
			v := strings.TrimLeft(s[i:], " \t")
			if strings.HasPrefix(v, "=") || strings.HasPrefix(v, ":") {
				v = strings.TrimLeft(v[1:], " \t")
			}
			return key.String(), v == "", key.Len() > 0
		}
		if c == '\\' {
			i++
			if i >= len(s) || !strings.ContainsRune(`\ :=#!`, rune(s[i])) {
				return "", false, false
			}
			c = s[i]
		}
		key.WriteByte(c)
	}
	return key.String(), true, key.Len() > 0
}
func auditSavedJavaProperties(_ context.Context, lines []string, _ al.Inputs) (any, error) {
	seen := map[string]bool{}
	dup, empty, continued := []any{}, []any{}, []any{}
	var assigns int64
	for i := 0; i < len(lines); i++ {
		row := strings.TrimLeft(lines[i], " \t")
		if row == "" || strings.HasPrefix(row, "#") || strings.HasPrefix(row, "!") {
			continue
		}
		ord := int64(i)
		if configEscaped(row, len(row)) {
			continued = append(continued, ord)
			for configEscaped(row, len(row)) {
				i++
				if i == len(lines) {
					return bad()
				}
				row = row[:len(row)-1] + strings.TrimLeft(lines[i], " \t")
				if len(row) > 8192 {
					return nil, al.Reject(al.Limit)
				}
			}
		}
		key, none, ok := javaLiteralKey(row)
		if !ok || len(key) > 512 {
			return bad()
		}
		assigns++
		if seen[key] {
			dup = append(dup, ord)
		}
		seen[key] = true
		if none {
			empty = append(empty, ord)
		}
	}
	return al.Inputs{"assignments": assigns, "duplicate_ordinals": dup, "empty_value_ordinals": empty, "continuation_ordinals": continued}, nil
}

var configTSC = regexp.MustCompile(`^(?:[^\r\n]+\(([1-9][0-9]{0,8}),([1-9][0-9]{0,8})\): )?(error|warning) TS([1-9][0-9]{0,5}): .+$`)

func auditSavedTSC(_ context.Context, lines []string, _ al.Inputs) (any, error) {
	rows := []any{}
	for i, line := range lines {
		if line == "" {
			continue
		}
		m := configTSC.FindStringSubmatch(line)
		if m == nil {
			return bad()
		}
		n, _ := strconv.ParseInt(m[4], 10, 64)
		rows = append(rows, al.Inputs{"line_ordinal": int64(i), "code": n, "severity": m[3], "has_location": m[1] != ""})
	}
	return al.Inputs{"diagnostics": rows}, nil
}

var configUnitKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,63}$`)

func auditSavedSystemd(_ context.Context, lines []string, in al.Inputs) (any, error) {
	fields := in["singleton_keys"].([]any)
	if len(fields) > 64 {
		return nil, al.Reject(al.Limit)
	}
	single := map[string]bool{}
	for _, raw := range fields {
		s, ok := raw.(string)
		if !ok || !configUnitKey.MatchString(s) || single[s] {
			return bad()
		}
		single[s] = true
	}
	section := ""
	sections := map[string]bool{}
	type key struct{ section, directive string }
	seen := map[key]bool{}
	duplicates, resets := []any{}, []any{}
	var directives int64
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if configEscaped(line, len(line)) {
			return bad()
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") || !configUnitKey.MatchString(line[1:len(line)-1]) {
				return bad()
			}
			section = line[1 : len(line)-1]
			sections[section] = true
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || section == "" || !configUnitKey.MatchString(k) {
			return bad()
		}
		directives++
		id := key{section, k}
		if single[k] && seen[id] {
			duplicates = append(duplicates, int64(i))
		}
		seen[id] = true
		if strings.TrimSpace(v) == "" {
			resets = append(resets, int64(i))
		}
	}
	return al.Inputs{"distinct_sections": int64(len(sections)), "directives": directives, "repeat_singleton_ordinals": duplicates, "empty_assignment_ordinals": resets}, nil
}
