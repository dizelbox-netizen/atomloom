package std

import (
	"context"
	"encoding/base64"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedDevMaxText = 128 << 10
const savedDevMaxRows = 512

func registerSavedDeveloperArtifacts(r *al.Registry) error {
	text := al.Ports{"text": al.String}
	ops := []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"build.audit_saved_go_sum", text, auditSavedGoSum},
		{"build.audit_saved_compile_commands", text, auditSavedCompileCommands},
		{"api.audit_saved_grpc_status", al.Ports{"rows": al.Records}, auditSavedGRPCStatus},
		{"test.audit_saved_tap", text, auditSavedTAP},
		{"config.audit_saved_editorconfig", text, auditSavedEditorConfig},
		{"logs.audit_saved_segment_offsets_int", al.Ports{"rows": al.Records, "length": al.Int}, auditSavedSegmentOffsets},
	}
	for _, item := range ops {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: item.name, Version: "1.0.0", Inputs: item.ports,
			Effect: al.Pure, Output: al.Object}, Apply: item.fn}); e != nil {
			return e
		}
	}
	return nil
}

func savedDevText(in al.Inputs) (string, error) {
	s := in["text"].(string)
	if len(s) > savedDevMaxText {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}

func savedDevLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func savedDevLabel(s string, cap int) bool {
	return len(s) > 0 && len(s) <= cap && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

var savedDevModule = regexp.MustCompile(`^[A-Za-z0-9_.~+-]+(?:/[A-Za-z0-9_.~+-]+)*$`)
var savedDevVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?(?:\+[A-Za-z0-9.-]+)?(?:/go\.mod)?$`)

func auditSavedGoSum(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedDevText(in)
	if e != nil {
		return nil, e
	}
	lines := savedDevLines(s)
	if len(lines) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	type k struct{ module, version string }
	seen := map[k]map[string]bool{}
	duplicates, conflicts := []any{}, []any{}
	var moduleFiles int64
	for i, row := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		parts := strings.Split(strings.TrimSuffix(row, "\r"), " ")
		if len(parts) != 3 || len(parts[0]) > 512 || len(parts[1]) > 128 || !savedDevModule.MatchString(parts[0]) || !savedDevVersion.MatchString(parts[1]) {
			return bad()
		}
		raw, ok := strings.CutPrefix(parts[2], "h1:")
		if !ok || len(raw) != 44 {
			return bad()
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(raw)
		if err != nil || len(decoded) != 32 || base64.StdEncoding.EncodeToString(decoded) != raw {
			return bad()
		}
		key := k{parts[0], parts[1]}
		values := seen[key]
		if values == nil {
			values = map[string]bool{}
			seen[key] = values
			if strings.HasSuffix(parts[1], "/go.mod") {
				moduleFiles++
			}
		} else if values[raw] {
			duplicates = append(duplicates, int64(i))
		} else {
			conflicts = append(conflicts, int64(i))
		}
		values[raw] = true
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(lines)), "module_version_keys": int64(len(seen)) - moduleFiles,
		"go_mod_keys": moduleFiles, "duplicate_ordinals": duplicates, "conflicting_ordinals": conflicts}, nil
}

func auditSavedCompileCommands(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedDevText(in)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := al.Decode([]byte(s))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	rows, ok := raw.([]any)
	if !ok {
		return bad()
	}
	if len(rows) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	type key struct{ dir, name string }
	sources := map[key]bool{}
	outputs := map[key]bool{}
	repeated, outputCollisions := []any{}, []any{}
	var argvRows, missingOutput int64
	for i, value := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := value.(al.Inputs)
		dir, a := r["directory"].(string)
		file, b := r["file"].(string)
		cmd, command := r["command"]
		argv, arguments := r["arguments"]
		target, writes := r["output"]
		if !ok || len(r) < 3 || len(r) > 4 || !a || !b || !savedDevLabel(dir, 2048) || !savedDevLabel(file, 2048) ||
			command == arguments || len(r) == 4 && !writes {
			return bad()
		}
		if command {
			x, ok := cmd.(string)
			if !ok || !savedDevLabel(x, 8192) || strings.TrimSpace(x) == "" {
				return bad()
			}
		} else {
			l, ok := argv.([]any)
			if !ok || len(l) == 0 || len(l) > 256 {
				return bad()
			}
			for j, v := range l {
				x, ok := v.(string)
				// Empty arguments after argv[0] are valid data.
				if !ok || len(x) > 2048 || j == 0 && x == "" || strings.IndexFunc(x, unicode.IsControl) >= 0 {
					return bad()
				}
			}
			argvRows++
		}
		k := key{dir, file}
		if sources[k] {
			repeated = append(repeated, int64(i))
		}
		sources[k] = true
		if !writes {
			missingOutput++
			continue
		}
		output, ok := target.(string)
		if !ok || !savedDevLabel(output, 2048) {
			return bad()
		}
		k = key{dir, output}
		if outputs[k] {
			outputCollisions = append(outputCollisions, int64(i))
		}
		outputs[k] = true
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(rows)), "unique_units": int64(len(sources)), "argument_vector_rows": argvRows,
		"missing_output_count": missingOutput, "repeat_unit_ordinals": repeated, "repeat_output_ordinals": outputCollisions}, nil
}

func auditSavedGRPCStatus(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	empty, ambiguous := []any{}, []any{}
	counts := make([]int64, 17)
	for i, value := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := value.(al.Inputs)
		list, ok := r["values"].([]any)
		if !ok || len(r) != 1 || len(list) > 16 {
			return bad()
		}
		var code int
		for _, raw := range list {
			x, ok := raw.(string)
			if !ok || len(x) < 1 || len(x) > 2 || x[0] < '0' || x[0] > '9' {
				return bad()
			}
			n, e := strconv.Atoi(x)
			if e != nil || n < 0 || n > 16 || strconv.Itoa(n) != x {
				return bad()
			}
			code = n
		}
		switch len(list) {
		case 0:
			empty = append(empty, int64(i))
		case 1:
			counts[code]++
		default:
			ambiguous = append(ambiguous, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	hist := make([]any, len(counts))
	for i, n := range counts {
		hist[i] = n
	}
	return al.Inputs{"by_code": hist, "missing_ordinals": empty, "ambiguous_ordinals": ambiguous}, nil
}

var savedTAPCase = regexp.MustCompile(`^(ok|not ok) ([1-9][0-9]*)(?: - ([^#]*))?(?: # ((?i:TODO|SKIP))(?: .*)?)?$`)
var savedTAPPlan = regexp.MustCompile(`^1\.\.(0|[1-9][0-9]*)(?: # (?i:SKIP)(?: .*)?)?$`)

func auditSavedTAP(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedDevText(in)
	if e != nil {
		return nil, e
	}
	lines := savedDevLines(s)
	if len(lines) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	if len(lines) == 0 || strings.TrimSuffix(lines[0], "\r") != "TAP version 13" {
		return bad()
	}
	plan := int64(-1)
	count, passed, skipped, todo, todoPass := int64(0), int64(0), int64(0), int64(0), int64(0)
	failed := []any{}
	trailingPlan := false
	for i, line := range lines[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line = strings.TrimSuffix(line, "\r")
		if !savedDevLabel(line, 8192) && line != "" {
			return bad()
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := savedTAPPlan.FindStringSubmatch(line); m != nil {
			if plan >= 0 {
				return bad()
			}
			n, e := strconv.ParseInt(m[1], 10, 64)
			if e != nil || n > savedDevMaxRows || strings.Contains(line, " # ") && n != 0 {
				return bad()
			}
			plan = n
			trailingPlan = count > 0
			continue
		}
		m := savedTAPCase.FindStringSubmatch(line)
		if m == nil || trailingPlan {
			return bad()
		}
		n, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil || n != count+1 {
			return bad()
		}
		count = n
		switch strings.ToUpper(m[4]) {
		case "SKIP":
			if m[1] != "ok" {
				return bad()
			}
			skipped++
		case "TODO":
			todo++
			if m[1] == "ok" {
				todoPass++
			}
		default:
			if m[1] == "ok" {
				passed++
			} else {
				failed = append(failed, int64(i+1))
			}
		}
	}
	if plan < 0 {
		return bad()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"declared_tests": plan, "observed_tests": count, "plan_matches": plan == count, "passed": passed,
		"skipped": skipped, "todo": todo, "todo_unexpected_pass": todoPass, "failed_line_ordinals": failed}, nil
}

var savedEditorKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func auditSavedEditorConfig(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedDevText(in)
	if e != nil {
		return nil, e
	}
	lines := savedDevLines(s)
	if len(lines) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	sectionKeys := map[string]bool{}
	sections, properties := int64(0), int64(0)
	rootPresent, root := false, false
	duplicates := []any{}
	for i, line := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// Tabs are allowed as outer whitespace or around an assignment.
		line = strings.Trim(strings.TrimSuffix(line, "\r"), " \t")
		if len(line) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if len(line) < 3 || !strings.HasSuffix(line, "]") || !savedDevLabel(line[1:len(line)-1], 512) {
				return bad()
			}
			sections++
			sectionKeys = map[string]bool{}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.ToLower(strings.Trim(key, " \t"))
		value = strings.Trim(value, " \t")
		if !ok || !savedEditorKey.MatchString(key) || !savedDevLabel(value, 4096) {
			return bad()
		}
		if sections == 0 {
			if rootPresent || key != "root" {
				return bad()
			}
			switch strings.ToLower(value) {
			case "true":
				root = true
			case "false":
			default:
				return bad()
			}
			rootPresent = true
			continue
		}
		if key == "root" {
			return bad()
		}
		properties++
		if sectionKeys[key] {
			duplicates = append(duplicates, int64(i))
		}
		sectionKeys[key] = true
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"sections": sections, "properties": properties, "root_declared": rootPresent, "root": root, "duplicate_line_ordinals": duplicates}, nil
}

func auditSavedSegmentOffsets(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	length := in["length"].(int64)
	if length < 0 {
		return bad()
	}
	if len(rows) > savedDevMaxRows {
		return nil, al.Reject(al.Limit)
	}
	type segment struct {
		start, end int64
		ord        int
	}
	list := make([]segment, 0, len(rows))
	for i, value := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := value.(al.Inputs)
		at, a := r["offset"].(int64)
		size, b := r["size"].(int64)
		if len(r) != 2 || !a || !b || at < 0 || size <= 0 || at > length || size > length-at {
			return bad()
		}
		list = append(list, segment{at, at + size, i})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].start != list[j].start {
			return list[i].start < list[j].start
		}
		return list[i].ord < list[j].ord
	})
	var end, covered, gaps int64
	touch := make([]bool, len(rows))
	for _, x := range list {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x.start > end {
			gaps++
			end = x.start
		} else if x.start < end {
			touch[x.ord] = true
		}
		if x.end > end {
			covered += x.end - end
			end = x.end
		}
	}
	if end < length {
		gaps++
	}
	overlap := []any{}
	for i, b := range touch {
		if b {
			overlap = append(overlap, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"covered_bytes": covered, "unobserved_bytes": length - covered, "gap_count": gaps, "overlap_ordinals": overlap}, nil
}
