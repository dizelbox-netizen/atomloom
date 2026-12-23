package std

import (
	"context"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const devFormatBytes = 128 << 10
const devFormatRows = 512

func registerSavedDeveloperFormats(r *al.Registry) error {
	text := al.Ports{"text": al.String}
	ops := []struct {
		name string
		in   al.Ports
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"config.audit_dotenv_keys", text, auditDotenvKeys},
		{"test.audit_junit_summary", text, auditJUnit},
		{"build.audit_make_depfile", text, auditMakeDepfile},
		{"api.audit_saved_jsonrpc", al.Ports{"rows": al.Records}, auditSavedJSONRPC},
		{"git.audit_saved_submodule_status", text, auditSubmoduleStatus},
		{"quality.audit_saved_sarif_results", text, auditSavedSARIF},
	}
	for _, op := range ops {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: al.Object, Effect: al.Pure}, Apply: op.fn}); e != nil {
			return e
		}
	}
	return nil
}

func devFormatText(in al.Inputs) (string, error) {
	s := in["text"].(string)
	if len(s) > devFormatBytes {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}

func devFormatLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func devFormatPrintable(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

var devEnvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func auditDotenvKeys(ctx context.Context, in al.Inputs) (any, error) {
	s, e := devFormatText(in)
	if e != nil {
		return nil, e
	}
	ls := devFormatLines(s)
	if len(ls) > devFormatRows {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	duplicates, empty := []any{}, []any{}
	var assignments int64
	for i, line := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line = strings.TrimSuffix(line, "\r")
		if len(line) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		line = strings.TrimLeft(line, " \t")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || !devEnvKey.MatchString(key) || strings.IndexFunc(value, func(r rune) bool {
			return unicode.IsControl(r) && r != '\t'
		}) >= 0 {
			return bad()
		}
		assignments++
		if seen[key] {
			duplicates = append(duplicates, int64(i))
		}
		seen[key] = true
		if value == "" {
			empty = append(empty, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"assignment_count": assignments, "unique_key_count": int64(len(seen)), "duplicate_line_ordinals": duplicates, "empty_value_line_ordinals": empty}, nil
}

type devJUnitCounts struct{ tests, failures, errors, skipped int64 }

func (c *devJUnitCounts) add(o devJUnitCounts) {
	c.tests += o.tests
	c.failures += o.failures
	c.errors += o.errors
	c.skipped += o.skipped
}

type devJUnitNode struct {
	tag      string
	expected map[string]int64
	actual   devJUnitCounts
	ordinal  int64
}

func junitMismatch(n devJUnitNode) bool {
	actual := map[string]int64{"tests": n.actual.tests, "failures": n.actual.failures, "errors": n.actual.errors, "skipped": n.actual.skipped}
	for k, v := range n.expected {
		if actual[k] != v {
			return true
		}
	}
	return false
}
func auditJUnit(ctx context.Context, in al.Inputs) (any, error) {
	s, e := devFormatText(in)
	if e != nil {
		return nil, e
	}
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = true
	stack := []devJUnitNode{}
	suites, badSuites := int64(0), []any{}
	var total devJUnitCounts
	var rootClosed, rootMismatch bool
	for n := 0; ; n++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if n > 8192 {
			return nil, al.Reject(al.Limit)
		}
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return bad()
		}
		switch v := tok.(type) {
		case xml.Directive:
			return bad()
		case xml.ProcInst:
			if n != 0 || v.Target != "xml" {
				return bad()
			}
		case xml.StartElement:
			if len(stack) > 5 || v.Name.Space != "" || rootClosed {
				return bad()
			}
			tag := v.Name.Local
			parent := ""
			if len(stack) != 0 {
				parent = stack[len(stack)-1].tag
			}
			valid := false
			switch parent {
			case "":
				valid = tag == "testsuites" || tag == "testsuite"
			case "testsuites":
				valid = tag == "testsuite"
			case "testsuite":
				valid = tag == "testcase" || tag == "system-out" || tag == "system-err" || tag == "properties"
			case "testcase":
				valid = tag == "failure" || tag == "error" || tag == "skipped" || tag == "system-out" || tag == "system-err"
			case "properties":
				valid = tag == "property"
			}
			if !valid {
				return bad()
			}
			x := devJUnitNode{tag: tag, expected: map[string]int64{}}
			attrs := map[xml.Name]bool{}
			for _, a := range v.Attr {
				if a.Name.Space != "" || attrs[a.Name] {
					return bad()
				}
				attrs[a.Name] = true
				switch a.Name.Local {
				case "tests", "failures", "errors", "skipped":
					if tag != "testsuite" && tag != "testsuites" {
						continue
					}
					n, err := strconv.ParseUint(a.Value, 10, 63)
					if err != nil {
						return bad()
					}
					x.expected[a.Name.Local] = int64(n)
				}
			}
			if tag == "testsuite" {
				if suites == devFormatRows {
					return nil, al.Reject(al.Limit)
				}
				x.ordinal = suites
				suites++
			}
			stack = append(stack, x)
		case xml.EndElement:
			if len(stack) == 0 {
				return bad()
			}
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if x.tag != v.Name.Local || v.Name.Space != "" {
				return bad()
			}
			last := len(stack) - 1
			switch x.tag {
			case "failure", "error", "skipped":
				parent := &stack[last].actual
				if parent.failures+parent.errors+parent.skipped != 0 {
					return bad()
				}
				switch x.tag {
				case "failure":
					parent.failures++
				case "error":
					parent.errors++
				case "skipped":
					parent.skipped++
				}
			case "testcase":
				if total.tests == devFormatRows {
					return nil, al.Reject(al.Limit)
				}
				x.actual.tests = 1
				total.add(x.actual)
				stack[last].actual.add(x.actual)
			case "testsuite":
				if junitMismatch(x) {
					badSuites = append(badSuites, x.ordinal)
				}
				if last >= 0 {
					stack[last].actual.add(x.actual)
				}
			case "testsuites":
				rootMismatch = junitMismatch(x)
			}
			if len(stack) == 0 {
				rootClosed = true
			}
		case xml.CharData:
			tag := ""
			if len(stack) != 0 {
				tag = stack[len(stack)-1].tag
			}
			switch tag {
			case "failure", "error", "skipped", "system-out", "system-err", "property":
			default:
				if strings.TrimSpace(string(v)) != "" {
					return bad()
				}
			}
		}
	}
	if !rootClosed || len(stack) != 0 {
		return bad()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"suite_count": suites, "tests": total.tests, "failures": total.failures, "errors": total.errors,
		"skipped": total.skipped, "mismatched_suite_ordinals": badSuites, "aggregate_mismatch": rootMismatch}, nil
}

func auditMakeDepfile(ctx context.Context, in al.Inputs) (any, error) {
	s, e := devFormatText(in)
	if e != nil {
		return nil, e
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\\\n", " ")
	if strings.ContainsRune(s, '\r') {
		return bad()
	}
	out := []any{}
	for _, line := range devFormatLines(s) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(out) == devFormatRows {
			return nil, al.Reject(al.Limit)
		}
		words := []string{}
		separator := -1
		var word strings.Builder
		flush := func() {
			if word.Len() != 0 {
				words = append(words, word.String())
				word.Reset()
			}
		}
		for i := 0; i < len(line); i++ {
			c := line[i]
			switch c {
			case ' ', '\t':
				flush()
			case ':':
				flush()
				if separator != -1 {
					return bad()
				}
				separator = len(words)
			case '\\':
				i++
				if i == len(line) || !strings.ContainsRune(" \\#:", rune(line[i])) {
					return bad()
				}
				word.WriteByte(line[i])
			default:
				if c < 32 || c == 127 || strings.ContainsRune("$#%;|=", rune(c)) {
					return bad()
				}
				word.WriteByte(c)
			}
		}
		flush()
		if separator < 1 || len(words) > 513 {
			return bad()
		}
		targets := map[string]bool{}
		seen := map[string]bool{}
		var duplicate int64
		for i, v := range words {
			if len(v) > 512 || !devFormatPrintable(v) {
				return bad()
			}
			if i < separator {
				if targets[v] {
					return bad()
				}
				targets[v] = true
			} else {
				if seen[v] {
					duplicate++
				}
				seen[v] = true
			}
		}
		out = append(out, al.Inputs{"target_count": int64(separator), "dependency_count": int64(len(words) - separator), "duplicate_dependencies": duplicate})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"rules": out}, nil
}

func auditSavedJSONRPC(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > devFormatRows {
		return nil, al.Reject(al.Limit)
	}
	type key struct {
		s    string
		n    int64
		text bool
	}
	type call struct {
		at   int
		done bool
	}
	requests := map[key]call{}
	missing, repeated, errors, open := []any{}, []any{}, []any{}, []any{}
	var notifications int64
	for i, value := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := value.(al.Inputs)
		kind, ok := row["kind"].(string)
		id, exists := row["id"]
		if len(row) != 2 || !ok || !exists {
			return bad()
		}
		if kind == "notification" {
			if id != nil {
				return bad()
			}
			notifications++
			continue
		}
		var k key
		switch x := id.(type) {
		case string:
			if len(x) > 128 || !devFormatPrintable(x) {
				return bad()
			}
			k = key{s: x, text: true}
		case int64:
			k = key{n: x}
		default:
			return bad()
		}
		c, observed := requests[k]
		switch kind {
		case "request":
			if observed {
				return bad()
			}
			requests[k] = call{at: i}
		case "result", "error":
			if !observed {
				missing = append(missing, int64(i))
				continue
			}
			if c.done {
				repeated = append(repeated, int64(i))
				continue
			}
			c.done = true
			requests[k] = c
			if kind == "error" {
				errors = append(errors, int64(i))
			}
		default:
			return bad()
		}
	}
	order := make([]bool, len(rows))
	for _, c := range requests {
		if !c.done {
			order[c.at] = true
		}
	}
	for i, yes := range order {
		if yes {
			open = append(open, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"notifications": notifications, "matched_error_ordinals": errors, "unmatched_response_ordinals": missing,
		"duplicate_response_ordinals": repeated, "open_request_ordinals": open}, nil
}

var devSubmoduleLine = regexp.MustCompile(`^([ +U-])([0-9a-f]{40}|[0-9a-f]{64}) (.+)$`)

func auditSubmoduleStatus(ctx context.Context, in al.Inputs) (any, error) {
	s, e := devFormatText(in)
	if e != nil {
		return nil, e
	}
	rows := devFormatLines(s)
	if len(rows) > devFormatRows {
		return nil, al.Reject(al.Limit)
	}
	uninitialized, changed, conflicts := []any{}, []any{}, []any{}
	var matches int64
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := devSubmoduleLine.FindStringSubmatch(row)
		if m == nil || len(m[3]) > 2048 || strings.TrimSpace(m[3]) == "" || !devFormatPrintable(m[3]) {
			return bad()
		}
		switch m[1] {
		case " ":
			matches++
		case "-":
			uninitialized = append(uninitialized, int64(i))
		case "+":
			changed = append(changed, int64(i))
		case "U":
			conflicts = append(conflicts, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"recorded_matches": matches, "uninitialized_ordinals": uninitialized, "different_revision_ordinals": changed, "conflict_ordinals": conflicts}, nil
}

func auditSavedSARIF(ctx context.Context, in al.Inputs) (any, error) {
	s, e := devFormatText(in)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	v, e := al.Decode([]byte(s))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	doc, ok := v.(al.Inputs)
	runs, has := doc["runs"].([]any)
	if !ok || !has || doc["version"] != "2.1.0" {
		return bad()
	}
	if len(runs) > 64 {
		return nil, al.Reject(al.Limit)
	}
	levels := map[string]int64{"error": 0, "warning": 0, "note": 0, "none": 0}
	var results, suppressed int64
	for _, raw := range runs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		run, ok := raw.(al.Inputs)
		if !ok {
			return bad()
		}
		field, present := run["results"]
		if !present {
			continue
		}
		list, ok := field.([]any)
		if !ok {
			return bad()
		}
		if int(results)+len(list) > devFormatRows {
			return nil, al.Reject(al.Limit)
		}
		for _, raw := range list {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			item, ok := raw.(al.Inputs)
			if !ok {
				return bad()
			}
			level := "warning"
			if v, present := item["level"]; present {
				level, ok = v.(string)
				if !ok {
					return bad()
				}
			}
			if _, exists := levels[level]; !exists {
				return bad()
			}
			accepted := false
			if raw, present := item["suppressions"]; present {
				tags, ok := raw.([]any)
				if !ok || len(tags) > 32 {
					return bad()
				}
				for _, tag := range tags {
					t, ok := tag.(al.Inputs)
					if !ok {
						return bad()
					}
					if raw, present := t["status"]; present {
						status, ok := raw.(string)
						if !ok {
							return bad()
						}
						switch status {
						case "accepted":
							accepted = true
						case "underReview", "rejected":
						default:
							return bad()
						}
					}
				}
			}
			levels[level]++
			results++
			if accepted {
				suppressed++
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"run_count": int64(len(runs)), "result_count": results, "error": levels["error"], "warning": levels["warning"],
		"note": levels["note"], "none": levels["none"], "explicitly_suppressed_results": suppressed}, nil
}
