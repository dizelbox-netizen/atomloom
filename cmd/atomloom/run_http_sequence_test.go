package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRunHTTPSequenceCommand(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	formula := file("twice.loom", `loom 1;
formula status;
input base: string;
input item: string;
let key = url.encode_path_segment@1.0.0(segment = $inputs.item);
let target = text.concat@1.0.0(left = $inputs.base, right = $steps.key);
let before = http.get@1.0.0(url = $steps.target);
let after = http.get@1.0.0(url = $steps.target) after before;
output before = $steps.before;
output after = $steps.after;`)
	input := file("input.json", `{"base":"https://example.invalid/jobs/","item":"box/7"}`)
	const manifest = `{"schema":1,"gets":[{"step":"before","url":"https://example.invalid/jobs/box%2F7"},{"step":"after","url":"https://example.invalid/jobs/box%2F7"}]}`
	const replies = `{"schema":1,"replies":[{"step":"before","body":""},{"step":"after","body":"complete"}]}`
	allow := file("manifest.json", manifest)
	response := file("responses.json", replies)
	args := []string{"run-http-sequence", formula, "--input", input, "--allow-gets", allow, "--replay", response}
	var out, diag bytes.Buffer
	if code := execute(t.Context(), args, &out, &diag); code != 0 || diag.Len() != 0 || strings.TrimSpace(out.String()) != `{"after":"complete","before":""}` {
		t.Fatal(code, out.String(), diag.String())
	}
	reject := func(a []string) {
		t.Helper()
		var out, diag bytes.Buffer
		if code := execute(t.Context(), a, &out, &diag); code == 0 || out.Len() != 0 || !json.Valid(diag.Bytes()) || strings.Contains(diag.String(), "private-example") {
			t.Fatal("request accepted or data leaked", code)
		}
	}
	for _, broken := range []string{
		strings.Replace(manifest, `"schema":1`, `"schema":1,"schema":1`, 1),
		strings.Replace(manifest, `"schema":1`, `"schema":1,"token":"private-example"`, 1),
		strings.Replace(manifest, `"url":`, `"URL":`, 1),
		strings.Replace(manifest, "before", "after", 1),
		strings.Replace(manifest, "box%2F7", "box/7", 1),
		`{"schema":1,"gets":[]}`,
	} {
		a := slices.Clone(args)
		a[5] = file("bad.json", broken)
		reject(a)
	}
	for _, broken := range []string{
		strings.Replace(replies, `,"body":""`, "", 1),
		strings.Replace(replies, `"body":""`, `"body":null`, 1),
		strings.Replace(replies, `"body":""`, `"body":"","url":"private-example"`, 1),
		strings.Replace(replies, "before", "after", 1),
		`{"schema":1,"replies":[]}`,
		`{"schema":1,"replies":[{"step":"before","body":""}]}`,
	} {
		a := slices.Clone(args)
		a[7] = file("bad.json", broken)
		reject(a)
	}
	a := slices.Clone(args)
	a[0] = "run-http"
	reject(a)
	a = slices.Clone(args)
	a[4] = "--allow-get"
	reject(a)
	reject(append(slices.Clone(args), "--bearer-stdin"))
}
