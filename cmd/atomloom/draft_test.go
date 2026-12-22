package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDraftCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name, value string) string {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		if e := os.WriteFile(path, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	contract := `{"description":"Return the exact supplied integer after adding one","inputs":{"n":"int64"},"outputs":{"result":"int64"},"allow":["integer.add@1.0.0"]}`
	draft := `{"schema":1,"name":"increment","inputs":{"n":"int64"},"steps":[{"id":"x","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":1}}}],"outputs":{"result":{"ref":"steps.x"}}}`
	cases := `[{"case_id":"large","input":{"n":9223372036854775806},"expected":{"result":9223372036854775807}},{"case_id":"small","input":{"n":0},"expected":{"result":1}}]`
	args := []string{"check-draft", write("contract", contract), write("proposal", draft), write("cases", cases)}
	var out, stderr bytes.Buffer
	if n := execute(context.Background(), args, &out, &stderr); n != 0 {
		t.Fatalf("%d: %s", n, stderr.String())
	}
	var report map[string]json.RawMessage
	if e := json.Unmarshal(out.Bytes(), &report); e != nil || len(report) != 3 || string(report["status"]) != "\"draft\"" || string(report["cases"]) != "2" || len(report["plan_hash"]) != 66 {
		t.Fatalf("report %s (%v)", out.String(), e)
	}
	bad := []struct {
		index         int
		name, content string
	}{
		{1, "unknown_contract", contract[:len(contract)-1] + `,"unknown":true}`},
		{1, "duplicate_contract", contract[:len(contract)-1] + `,"description":"duplicate"}`},
		{2, "self_expectation", draft[:len(draft)-1] + `,"cases":` + cases + `}`},
		{3, "unknown_case", `[{"case_id":"small","input":{"n":0},"expected":{"result":1},"family":"unexpected"}]`},
		{3, "bad_case", `[{"case_id":"small","input":{"n":0},"expected":{"result":99}}]`},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			changed := append([]string(nil), args...)
			changed[tc.index] = write(tc.name, tc.content)
			out.Reset()
			stderr.Reset()
			if n := execute(context.Background(), changed, &out, &stderr); n == 0 || out.Len() != 0 || !json.Valid(stderr.Bytes()) {
				t.Errorf("exit=%d out=%q error=%q", n, out.String(), stderr.String())
			}
			if bytes.Contains(stderr.Bytes(), []byte(dir)) || bytes.Contains(stderr.Bytes(), []byte("9223372036854775806")) {
				t.Error("error disclosed input/path")
			}
		})
	}
}
