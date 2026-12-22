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

func TestPairCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name, raw string) string {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	goal := write("goal", `{"left":"int64","right":"int64","output":"int64","allow":["integer.add@1.0.0"],"max_depth":1,"max_candidates":16}`)
	train := write("train", `[{"case_id":"train","family":"first","input":{"left":1,"right":2},"expected":{"result":3}}]`)
	valid := write("valid", `[{"case_id":"valid","family":"second","input":{"left":4,"right":5},"expected":{"result":9}}]`)
	hold := write("hold", `[{"case_id":"hold","family":"third","input":{"left":8,"right":13},"expected":{"result":21}}]`)
	artifact := filepath.Join(dir, "frozen.json")
	run := func(want al.Code, args ...string) al.Inputs {
		t.Helper()
		var out, errs bytes.Buffer
		status := execute(context.Background(), args, &out, &errs)
		if want != "" {
			var detail al.Error
			if status == 0 || out.Len() != 0 || json.Unmarshal(errs.Bytes(), &detail) != nil || detail.Code != want {
				t.Fatalf("want %s; status %d, stdout %s, stderr %s", want, status, &out, &errs)
			}
			return nil
		}
		var data al.Inputs
		if status != 0 || errs.Len() != 0 || json.Unmarshal(out.Bytes(), &data) != nil {
			t.Fatalf("status %d, stdout %s, stderr %s", status, &out, &errs)
		}
		return data
	}
	create := []string{"synthesize-pair", goal, train, valid, "--out", artifact}
	if _, e := os.Stat(artifact); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	report := run("", create...)
	pin := report["sha256"].(string)
	if len(pin) != 64 || report["plan_sha256"] == nil || report["candidates"] == nil {
		t.Fatal(report)
	}
	got := run("", "verify-pair", artifact, pin, hold)
	if got["passed"] != true || got["sha256"] != pin || got["metrics"] == nil {
		t.Fatal(got)
	}
	run(al.Conflict, create...)
	run(al.Conflict, "verify-pair", artifact, strings.Repeat("0", 64), filepath.Join(dir, "missing.json"))
	run(al.Unavailable, "verify-pair", artifact, pin, filepath.Join(dir, "missing.json"))
	run(al.Conflict, "verify-pair", artifact, pin, train)
	run(al.Invalid, create[:4]...)
	duplicate := write("duplicate", `{"left":"int64","left":"int64","right":"int64","output":"int64","allow":["integer.add@1.0.0"],"max_depth":1,"max_candidates":16}`)
	run(al.Invalid, "synthesize-pair", duplicate, train, valid, "--out", filepath.Join(dir, "unused.json"))
}
