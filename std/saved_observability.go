package std

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const evidenceRows = 512
const evidenceBytes = 128 << 10

func registerSavedObservability(r *al.Registry) error {
	rows := al.Ports{"rows": al.Records}
	text := al.Ports{"text": al.String}
	ops := []struct {
		name string
		in   al.Ports
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"build.audit_go_coverprofile", text, auditSavedCover},
		{"test.audit_go_test_json", text, auditSavedTestJSON},
		{"trace.audit_parent_relationships", rows, auditSavedParents},
		{"logs.audit_failure_episodes_int", al.Ports{"rows": al.Records, "max_gap": al.Int}, auditFailureEpisodes},
		{"git.audit_unmerged_stages", rows, auditUnmergedStages},
		{"http.audit_saved_retry_attempts_int", al.Ports{"rows": al.Records, "min_delay": al.Int}, auditSavedRetries},
	}
	for _, op := range ops {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in,
			Output: al.Object, Effect: al.Pure}, Apply: op.fn}); err != nil {
			return err
		}
	}
	return nil
}

func evidenceError(code al.Code) (any, error) { return nil, al.Reject(code) }

func evidenceLabel(s string) bool {
	return len(s) > 0 && len(s) <= 512 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func evidenceRecords(in al.Inputs) ([]any, error) {
	rows := in["rows"].([]any)
	if len(rows) > evidenceRows {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}

func evidenceLines(text string) ([]string, error) {
	if len(text) > evidenceBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, al.Reject(al.Invalid)
	}
	if text == "" {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n"), nil
}

var coverprofileLine = regexp.MustCompile(`^([^\r\n]+):([1-9][0-9]*)\.([1-9][0-9]*),([1-9][0-9]*)\.([1-9][0-9]*) ([1-9][0-9]*) ([0-9]+)$`)

func auditSavedCover(ctx context.Context, in al.Inputs) (any, error) {
	lines, err := evidenceLines(in["text"].(string))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 || (lines[0] != "mode: set" && lines[0] != "mode: count" && lines[0] != "mode: atomic") {
		return bad()
	}
	if len(lines)-1 > evidenceRows {
		return evidenceError(al.Limit)
	}
	type key struct {
		path string
		pos  [4]int64
	}
	keys := make(map[key]bool)
	files := make(map[string]bool)
	var statements, covered, blocks int64
	for _, line := range lines[1:] {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		m := coverprofileLine.FindStringSubmatch(line)
		if m == nil || !evidenceLabel(m[1]) {
			return bad()
		}
		var n [6]int64
		for i := range n {
			n[i], err = strconv.ParseInt(m[i+2], 10, 64)
			if err != nil {
				return bad()
			}
		}
		k := key{m[1], [4]int64{n[0], n[1], n[2], n[3]}}
		if keys[k] || n[0] > n[2] || n[0] == n[2] && n[1] >= n[3] || lines[0] == "mode: set" && n[5] > 1 {
			return bad()
		}
		if statements > math.MaxInt64-n[4] {
			return evidenceError(al.Limit)
		}
		keys[k], files[m[1]] = true, true
		statements += n[4]
		if n[5] > 0 {
			blocks++
			covered += n[4]
		}
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"file_count": int64(len(files)), "block_count": int64(len(keys)), "covered_blocks": blocks,
		"statements": statements, "covered_statements": covered}, nil
}

// This parser accepts the deliberately small test2json event profile, not
// arbitrary JSONL. Decode each key separately to reject duplicates, and never
// retain Output text or use the floating-point Elapsed field for a report.
func savedTestFields(line string) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(strings.NewReader(line))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err = d.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, false
		}
		switch name {
		case "Time", "Action", "Package", "Test", "Elapsed", "Output":
		default:
			return nil, false
		}
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return nil, false
		}
		fields[name] = value
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') {
		return nil, false
	}
	_, err = d.Token()
	return fields, err == io.EOF
}

func savedTestString(raw json.RawMessage) (string, bool) {
	var v string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &v) != nil || strings.ContainsRune(v, '�') {
		return "", false
	}
	return v, true
}

var evidenceElapsed = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func auditSavedTestJSON(ctx context.Context, in al.Inputs) (any, error) {
	lines, err := evidenceLines(in["text"].(string))
	if err != nil {
		return nil, err
	}
	if len(lines) > evidenceRows {
		return evidenceError(al.Limit)
	}
	type key struct{ pkg, test string }
	type lifecycle struct {
		state   string
		ordinal int64
	}
	packages := make(map[string]string)
	tests := make(map[key]lifecycle)
	active := make(map[string]int)
	failed, incomplete := []any{}, []any{}
	var passed, skipped, failedPackages int64
	for i, line := range lines {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		f, ok := savedTestFields(line)
		act, a := savedTestString(f["Action"])
		pkg, b := savedTestString(f["Package"])
		if !ok || !a || !b || !evidenceLabel(pkg) {
			return bad()
		}
		var name string
		if raw, has := f["Test"]; has {
			var good bool
			name, good = savedTestString(raw)
			if !good || !evidenceLabel(name) {
				return bad()
			}
		}
		if raw, has := f["Time"]; has {
			value, good := savedTestString(raw)
			if !good || !evidenceLabel(value) {
				return bad()
			}
		}
		if raw, has := f["Elapsed"]; has && (!evidenceElapsed.Match(bytes.TrimSpace(raw)) ||
			(act != "pass" && act != "fail" && act != "skip")) {
			return bad()
		}
		if raw, has := f["Output"]; has {
			if _, good := savedTestString(raw); !good || act != "output" {
				return bad()
			}
		} else if act == "output" {
			return bad()
		}
		want := packages[pkg]
		if name == "" {
			if act == "start" && want == "" {
				packages[pkg] = "open"
				continue
			}
			if want != "open" {
				return bad()
			}
			switch act {
			case "output":
			case "pass", "fail", "skip":
				if active[pkg] != 0 {
					return bad()
				}
				if act == "fail" {
					failedPackages++
				}
				packages[pkg] = "closed"
			default:
				return bad()
			}
			continue
		}
		if want != "open" {
			return bad()
		}
		k := key{pkg, name}
		t := tests[k]
		switch act {
		case "run":
			if t.state != "" {
				return bad()
			}
			t = lifecycle{"run", int64(i)}
			active[pkg]++
		case "pause":
			if t.state != "run" {
				return bad()
			}
			t.state = "paused"
		case "cont":
			if t.state != "paused" {
				return bad()
			}
			t.state = "run"
		case "output":
			if t.state != "run" && t.state != "paused" {
				return bad()
			}
		case "pass", "fail", "skip":
			if t.state != "run" {
				return bad()
			}
			switch act {
			case "pass":
				passed++
			case "fail":
				failed = append(failed, int64(i))
			case "skip":
				skipped++
			}
			t.state = "closed"
			active[pkg]--
		default:
			return bad()
		}
		tests[k] = t
	}
	openAt := make([]bool, len(lines))
	for _, t := range tests {
		if t.state != "closed" {
			openAt[t.ordinal] = true
		}
	}
	for i, open := range openAt {
		if open {
			incomplete = append(incomplete, int64(i))
		}
	}
	var openPackages int64
	for _, status := range packages {
		if status == "open" {
			openPackages++
		}
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"event_count": int64(len(lines)), "passed_tests": passed, "skipped_tests": skipped,
		"failed_test_ordinals": failed, "open_test_start_ordinals": incomplete, "failed_packages": failedPackages,
		"open_packages": openPackages}, nil
}

func auditSavedParents(ctx context.Context, in al.Inputs) (any, error) {
	rows, err := evidenceRecords(in)
	if err != nil {
		return nil, err
	}
	type span struct {
		parent     string
		start, end int64
	}
	spans := make([]span, len(rows))
	ids := make(map[string]int)
	for i, value := range rows {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		r := value.(al.Inputs)
		id, a := r["id"].(string)
		start, b := r["start"].(int64)
		end, c := r["end"].(int64)
		parent, d := r["parent"]
		if len(r) != 4 || !a || !b || !c || !d || !evidenceLabel(id) || start > end {
			return bad()
		}
		if _, exists := ids[id]; exists {
			return bad()
		}
		var name string
		if parent != nil {
			var ok bool
			name, ok = parent.(string)
			if !ok || !evidenceLabel(name) {
				return bad()
			}
		}
		ids[id], spans[i] = i, span{name, start, end}
	}
	missing, outside, cycle := []any{}, []any{}, []any{}
	parentOf := make([]int, len(spans))
	cyclic := make([]bool, len(spans))
	// Temporary color is owned by the current path. Each edge is visited once.
	color := make([]int, len(spans))
	for i, x := range spans {
		parentOf[i] = -1
		if x.parent == "" {
			continue
		}
		if j, exists := ids[x.parent]; !exists {
			missing = append(missing, int64(i))
		} else {
			parentOf[i] = j
			if x.start < spans[j].start || x.end > spans[j].end {
				outside = append(outside, int64(i))
			}
		}
	}
	for i := range spans {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		path := []int{}
		j := i
		for j >= 0 && color[j] == 0 {
			color[j] = i + 1
			path = append(path, j)
			j = parentOf[j]
		}
		if j >= 0 && color[j] == i+1 {
			cyclic[j] = true
			for k := parentOf[j]; k != j; k = parentOf[k] {
				cyclic[k] = true
			}
		}
		for _, k := range path {
			color[k] = -1
		}
	}
	for i, yes := range cyclic {
		if yes {
			cycle = append(cycle, int64(i))
		}
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"span_count": int64(len(spans)), "missing_parent_ordinals": missing,
		"outside_parent_ordinals": outside, "cycle_ordinals": cycle}, nil
}

func auditFailureEpisodes(ctx context.Context, in al.Inputs) (any, error) {
	rows, err := evidenceRecords(in)
	if err != nil {
		return nil, err
	}
	gap := in["max_gap"].(int64)
	if gap < 0 {
		return bad()
	}
	type streamState struct {
		at      int64
		episode al.Inputs
	}
	streams := make(map[string]streamState)
	out := []any{}
	for i, value := range rows {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		r := value.(al.Inputs)
		stream, a := r["stream"].(string)
		at, b := r["at"].(int64)
		failed, c := r["failed"].(bool)
		prev, known := streams[stream]
		if len(r) != 3 || !a || !b || !c || !evidenceLabel(stream) || known && at < prev.at {
			return bad()
		}
		if prev.episode != nil && (uint64(at)-uint64(prev.at) > uint64(gap) || !failed) {
			if uint64(at)-uint64(prev.at) > uint64(gap) {
				prev.episode["end_reason"] = "gap"
			} else {
				prev.episode["end_reason"] = "recovered"
			}
			prev.episode = nil
		}
		if failed {
			if prev.episode == nil {
				prev.episode = al.Inputs{"first_ordinal": int64(i), "last_ordinal": int64(i), "failures": int64(1), "end_reason": "open"}
				out = append(out, prev.episode)
			} else {
				prev.episode["last_ordinal"] = int64(i)
				prev.episode["failures"] = prev.episode["failures"].(int64) + 1
			}
		}
		prev.at = at
		streams[stream] = prev
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(rows)), "episodes": out}, nil
}

func auditUnmergedStages(ctx context.Context, in al.Inputs) (any, error) {
	rows, err := evidenceRecords(in)
	if err != nil {
		return nil, err
	}
	type group struct {
		first int64
		modes [3]string
	}
	index := make(map[string]*group)
	groups := []*group{}
	for i, value := range rows {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		r := value.(al.Inputs)
		path, a := r["path"].(string)
		stage, b := r["stage"].(int64)
		mode, c := r["mode"].(string)
		if len(r) != 3 || !a || !b || !c || !evidenceLabel(path) || stage < 1 || stage > 3 ||
			(mode != "100644" && mode != "100755" && mode != "120000" && mode != "160000") {
			return bad()
		}
		g := index[path]
		if g == nil {
			g = &group{first: int64(i)}
			index[path] = g
			groups = append(groups, g)
		}
		if g.modes[stage-1] != "" {
			return bad()
		}
		g.modes[stage-1] = mode
	}
	out := []any{}
	for _, g := range groups {
		out = append(out, al.Inputs{"first_ordinal": g.first, "base": g.modes[0] != "", "ours": g.modes[1] != "",
			"theirs": g.modes[2] != "", "side_modes_differ": g.modes[1] != "" && g.modes[2] != "" && g.modes[1] != g.modes[2]})
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(rows)), "groups": out}, nil
}

func auditSavedRetries(ctx context.Context, in al.Inputs) (any, error) {
	rows, err := evidenceRecords(in)
	if err != nil {
		return nil, err
	}
	delay := in["min_delay"].(int64)
	if delay < 0 {
		return bad()
	}
	type attempt struct {
		number, at int64
		retryable  bool
		ordinal    int64
	}
	last := make(map[string]attempt)
	gaps, early, terminal := []any{}, []any{}, []any{}
	for i, value := range rows {
		if ctx.Err() != nil {
			return evidenceError(al.Canceled)
		}
		r := value.(al.Inputs)
		key, a := r["request"].(string)
		number, b := r["attempt"].(int64)
		at, c := r["at"].(int64)
		ok, d := r["retryable"].(bool)
		prior, seen := last[key]
		if len(r) != 4 || !a || !b || !c || !d || !evidenceLabel(key) || number < 1 ||
			seen && (number <= prior.number || at < prior.at) {
			return bad()
		}
		n := int64(i)
		if !seen && number != 1 || seen && number-prior.number != 1 {
			gaps = append(gaps, n)
		}
		if seen {
			if !prior.retryable {
				terminal = append(terminal, n)
			} else if number-prior.number == 1 && uint64(at)-uint64(prior.at) < uint64(delay) {
				early = append(early, n)
			}
		}
		last[key] = attempt{number, at, ok, n}
	}
	openAt := make([]bool, len(rows))
	for _, current := range last {
		openAt[current.ordinal] = current.retryable
	}
	tail := []any{}
	for i, open := range openAt {
		if open {
			tail = append(tail, int64(i))
		}
	}
	if ctx.Err() != nil {
		return evidenceError(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(rows)), "gap_ordinals": gaps, "too_soon_ordinals": early,
		"after_terminal_ordinals": terminal, "retryable_tail_ordinals": tail}, nil
}
