package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestInferReferenceDraftCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name, raw string) string {
		t.Helper()
		p := filepath.Join(dir, name+".json")
		if e := os.WriteFile(p, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	const contractText = `{"description":"count trimmed text","inputs":{"text":"string"},"outputs":{"count":"int64"},"allow":["text.trim@1.0.0","text.rune_count@1.0.0"]}`
	const traceText = `[
		{"case_id":"private-select-a","family":"synthetic-a","steps":[
			{"id":"trim_a","use":"text.trim@1.0.0","bindings":{"text":"inputs.text"}},
			{"id":"count_a","use":"text.rune_count@1.0.0","bindings":{"text":"steps.trim_a"}}],"outputs":{"count":"steps.count_a"}},
		{"case_id":"private-select-b","family":"synthetic-b","steps":[
			{"id":"trim_a","use":"text.trim@1.0.0","bindings":{"text":"inputs.text"}},
			{"id":"count_a","use":"text.rune_count@1.0.0","bindings":{"text":"steps.trim_a"}}],"outputs":{"count":"steps.count_a"}},
		{"case_id":"private-select-c","family":"synthetic-c","steps":[
			{"id":"trim_a","use":"text.trim@1.0.0","bindings":{"text":"inputs.text"}},
			{"id":"count_a","use":"text.rune_count@1.0.0","bindings":{"text":"steps.trim_a"}}],"outputs":{"count":"steps.count_a"}}
	]`
	const holdoutText = `[{"case_id":"private-hold","family":"synthetic-d","input":{"text":" private "},"expected":{"count":7}}]`
	contract := write("contract", contractText)
	traces := write("traces", traceText)
	holdout := write("holdout", holdoutText)
	run := func(c, tfile, h string, want al.Code) al.Inputs {
		t.Helper()
		var out, errs bytes.Buffer
		status := execute(context.Background(), []string{"infer-trace-draft", c, tfile, h}, &out, &errs)
		if want != "" {
			var detail al.Error
			if status == 0 || out.Len() != 0 || json.Unmarshal(errs.Bytes(), &detail) != nil || detail.Code != want {
				t.Fatalf("want %s; status=%d stdout=%s stderr=%s", want, status, &out, &errs)
			}
			if strings.Contains(errs.String(), dir) || strings.Contains(errs.String(), "private") {
				t.Fatalf("unexpected rejected metadata: %s", &errs)
			}
			return nil
		}
		v, err := al.Decode(out.Bytes())
		if status != 0 || errs.Len() != 0 || err != nil {
			t.Fatalf("status=%d stdout=%s stderr=%s (%v)", status, &out, &errs, err)
		}
		if strings.Contains(out.String(), dir) || strings.Contains(out.String(), "private") {
			t.Fatalf("unexpected report metadata: %s", &out)
		}
		return v.(al.Inputs)
	}
	got := run(contract, traces, holdout, "")
	hash, ok := got["plan_hash"].(string)
	if len(got) != 4 || got["status"] != "draft" || got["cases"] != int64(1) || !ok || len(hash) != 64 {
		t.Fatal(got)
	}
	raw, e := json.Marshal(got["document"])
	if e != nil {
		t.Fatal(e)
	}
	f, e := al.Parse(raw)
	if e != nil || len(f.Steps) != 2 || f.Steps[0].Use != "text.trim@1.0.0" || f.Steps[1].Use != "text.rune_count@1.0.0" {
		t.Fatal(f, e)
	}
	run(contract, write("extra-payload", strings.Replace(traceText, `"bindings":`, `"payload":"private","bindings":`, 1)), holdout, al.Invalid)
	run(contract, write("duplicate", strings.Replace(traceText, `"bindings":`, `"id":"duplicate","bindings":`, 1)), holdout, al.Invalid)
	run(contract, write("literal", strings.Replace(traceText, `"inputs.text"`, `{"value":"private"}`, 1)), holdout, al.Invalid)
	run(write("deny-contract", strings.Replace(contractText, `,"text.rune_count@1.0.0"`, "", 1)), traces, holdout, al.Denied)
	run(contract, traces, write("failed-oracle", strings.Replace(holdoutText, `"count":7`, `"count":6`, 1)), al.Invalid)
	run(contract, traces, write("holdout-extra", strings.Replace(holdoutText, `"family":`, `"payload":"private","family":`, 1)), al.Invalid)
	run(contract, write("oversize", strings.Repeat(" ", referenceTraceBytes+1)), holdout, al.Limit)
	var out, errs bytes.Buffer
	if execute(context.Background(), []string{"infer-trace-draft", contract, traces, holdout, "--extra"}, &out, &errs) == 0 || out.Len() != 0 {
		t.Fatal("unexpected argument accepted")
	}
}
