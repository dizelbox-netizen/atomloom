package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestChainCLIFreezeBeforeHoldout(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(args ...string) (al.Inputs, al.Code) {
		t.Helper()
		var out, fail bytes.Buffer
		if execute(context.Background(), args, &out, &fail) != 0 {
			var e al.Error
			if err := json.Unmarshal(fail.Bytes(), &e); err != nil {
				t.Fatal(err, fail.String())
			}
			return nil, e.Code
		}
		v, e := al.Decode(out.Bytes())
		if e != nil {
			t.Fatal(e, out.String())
		}
		return v.(al.Inputs), ""
	}
	goal := put("goal", `{"input":"string","output":"string","allow":["text.trim@1.0.0","encoding.base64_decode@1.0.0"],"max_depth":3,"max_candidates":64}`)
	train := put("train", `[{"case_id":"private-train","family":"family-a","input":{"value":"IGFscGhhIA=="},"expected":{"result":"alpha"}}]`)
	valid := put("valid", `[{"case_id":"v","family":"family-b","input":{"value":"IGJldGEg"},"expected":{"result":"beta"}}]`)
	frozen := filepath.Join(dir, "frozen")
	draft, code := run("synthesize-chain", goal, "--train", train, "--validation", valid, "--out", frozen)
	if code != "" {
		t.Fatal(code)
	}
	digest := draft["sha256"].(string)
	original, err := os.ReadFile(frozen)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-train", "family-a", "IGFscGhhIA==", "alpha"} {
		if bytes.Contains(original, []byte(secret)) {
			t.Fatal("examples leaked into artifact")
		}
	}
	repeat := filepath.Join(dir, "repeat")
	reversed := put("other-goal", `{"input":"string","output":"string","allow":["encoding.base64_decode@1.0.0","text.trim@1.0.0"],"max_depth":3,"max_candidates":64}`)
	second, code := run("synthesize-chain", reversed, "--train", train, "--validation", valid, "--out", repeat)
	b, _ := os.ReadFile(repeat)
	if code != "" || second["sha256"] != digest || !bytes.Equal(b, original) {
		t.Fatal(code, second)
	}
	if _, code = run("synthesize-chain", goal, "--train", train, "--validation", valid, "--out", frozen); code != al.Conflict {
		t.Fatal(code)
	}
	verify := func(pin, path string) (al.Inputs, al.Code) {
		return run("verify-chain", frozen, "--sha256", pin, "--holdout", path)
	}
	if _, code = verify("bad", filepath.Join(dir, "nonexistent")); code != al.Conflict {
		t.Fatal("must reject artifact before reading holdout", code)
	}
	good := put("holdout", `[{"case_id":"h","family":"new","input":{"value":"IGdhbW1hIA=="},"expected":{"result":"gamma"}}]`)
	result, code := verify(digest, good)
	if code != "" || result["passed"] != true || result["metrics"].(al.Inputs)["Correct"] != int64(1) {
		t.Fatal(result, code)
	}
	for _, overlap := range []string{
		`[{"case_id":"other","family":"new","input":{"value":"IGFscGhhIA=="},"expected":{"result":"alpha"}}]`,
		`[{"case_id":"other","family":"family-b","input":{"value":"IGdhbW1hIA=="},"expected":{"result":"gamma"}}]`,
		`[{"case_id":"v","family":"new","input":{"value":"IGdhbW1hIA=="},"expected":{"result":"gamma"}}]`,
	} {
		if _, code = verify(digest, put("overlap", overlap)); code != al.Conflict {
			t.Fatal(code)
		}
	}
	wrong := put("wrong", `[{"case_id":"h","family":"new","input":{"value":"IGdhbW1hIA=="},"expected":{"result":"other"}}]`)
	result, code = verify(digest, wrong)
	if code != "" || result["passed"] != false || result["metrics"].(al.Inputs)["Wrong"] != int64(1) {
		t.Fatal(result, code)
	}
	if _, code = verify(digest, put("bad-json", `[{"case_id":"h","family":"new","input":{"value":"a","value":"b"},"expected":{"result":"a"}}]`)); code != al.Invalid {
		t.Fatal(code)
	}
	put("frozen", string(original)+" ")
	if _, code = verify(digest, good); code != al.Conflict {
		t.Fatal(code)
	}
}

func TestChainExamplesRetainLargeIntegers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "integers.json")
	if err := os.WriteFile(p, []byte(`[{"case_id":"h","family":"new","input":{"value":9007199254740993},"expected":{"result":9007199254740993}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	s, e := chainExamples(p)
	if e != nil || s[0].Input["value"] != int64(9007199254740993) {
		t.Fatal(s, e)
	}
}
