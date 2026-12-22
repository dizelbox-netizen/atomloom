package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMineTraceMotifsCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name, raw string) string {
		t.Helper()
		p := filepath.Join(dir, name+".json")
		if e := os.WriteFile(p, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	const goalText = `{"min_length":2,"max_length":2,"min_traces":2,"min_families":2,"max_results":5}`
	const traceText = `[
		{"case_id":"confidential-a","family":"private-inbox","operations":["text.trim@1.0.0","integer.add@1.0.0","text.trim@1.0.0","integer.add@1.0.0"]},
		{"case_id":"confidential-b","family":"private-calendar","operations":["text.trim@1.0.0","integer.add@1.0.0"]}
	]`
	goal := write("goal", goalText)
	traces := write("traces", traceText)
	run := func(goal, traces string, want al.Code) al.Inputs {
		t.Helper()
		var out, errs bytes.Buffer
		status := execute(context.Background(), []string{"mine-trace-motifs", goal, traces}, &out, &errs)
		if want != "" {
			var detail al.Error
			if status == 0 || out.Len() != 0 || json.Unmarshal(errs.Bytes(), &detail) != nil || detail.Code != want {
				t.Fatalf("want %s, status=%d stdout=%s stderr=%s", want, status, &out, &errs)
			}
			if strings.Contains(errs.String(), dir) || strings.Contains(errs.String(), "confidential-") || strings.Contains(errs.String(), "private-inbox") {
				t.Fatalf("private diagnostic: %s", &errs)
			}
			return nil
		}
		raw, e := al.Decode(out.Bytes())
		if status != 0 || errs.Len() != 0 || e != nil {
			t.Fatalf("status=%d stdout=%s stderr=%s error=%v", status, &out, &errs, e)
		}
		if strings.Contains(out.String(), dir) || strings.Contains(out.String(), "confidential-") || strings.Contains(out.String(), "private-inbox") {
			t.Fatalf("private report: %s", &out)
		}
		return raw.(al.Inputs)
	}
	want := al.Inputs{"status": "suggestions_only", "motifs": []any{al.Inputs{"operations": []any{"text.trim@1.0.0", "integer.add@1.0.0"}, "traces": int64(2), "families": int64(2)}}}
	if got := run(goal, traces, ""); !reflect.DeepEqual(want, got) {
		t.Fatal(got)
	}
	noMatches := write("no-matches", strings.Replace(goalText, `"min_traces":2`, `"min_traces":3`, 1))
	if got := run(noMatches, traces, ""); !reflect.DeepEqual(got["motifs"], []any{}) {
		t.Fatal(got)
	}
	run(write("extra", strings.Replace(goalText, `"max_results":5`, `"max_results":5,"unexpected":null`, 1)), traces, al.Invalid)
	run(write("duplicate-goal", strings.Replace(goalText, `"max_results":5`, `"max_results":5,"max_results":5`, 1)), traces, al.Invalid)
	run(goal, write("payload", strings.Replace(traceText, `"operations":`, `"payload":"confidential-text","operations":`, 1)), al.Invalid)
	run(goal, write("duplicate-trace", strings.Replace(traceText, `"operations":`, `"case_id":"duplicate","operations":`, 1)), al.Invalid)
	run(goal, write("bad-operation", strings.Replace(traceText, `"integer.add@1.0.0"`, "32", 1)), al.Invalid)
	run(goal, write("unknown-operation", strings.Replace(traceText, "integer.add@1.0.0", "does_not.exist@1.0.0", 1)), al.Version)
	run(write("oversized-goal", strings.Repeat(" ", motifGoalBytes+1)), traces, al.Limit)
	run(goal, write("oversized-traces", strings.Repeat(" ", motifTraceBytes+1)), al.Limit)
	var out, errs bytes.Buffer
	if execute(context.Background(), []string{"mine-trace-motifs", goal, traces, "--extra"}, &out, &errs) == 0 || out.Len() != 0 {
		t.Fatal("unknown CLI flag accepted")
	}
}
