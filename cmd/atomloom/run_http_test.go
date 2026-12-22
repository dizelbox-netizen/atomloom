package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestRunHTTPCommand(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected network access") }))
	defer srv.Close()
	target := srv.URL + "/one?x=2"
	dir := t.TempDir()
	file := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	formula := file("read.loom", `loom 1;
formula title;
input source: string;
let get = http.get@1.0.0(url = $inputs.source);
let title = text.trim@1.0.0(text = $steps.get);
output title = $steps.title;
`)
	input := file("input.json", `{"source":"`+target+`"}`)
	base := []string{"run-http", formula, "--input", input, "--allow-get", target}
	body := file("body.txt", "  synthetic response\n")
	for _, tc := range []struct{ path, want string }{{body, `{"title":"synthetic response"}`}, {file("empty", ""), `{"title":""}`}} {
		var stdout, stderr bytes.Buffer
		code := execute(t.Context(), append(slices.Clone(base), "--replay", tc.path), &stdout, &stderr)
		if code != 0 || stderr.Len() != 0 || strings.TrimSpace(stdout.String()) != tc.want {
			t.Fatal(code, stdout.String(), stderr.String())
		}
	}
	const marker = "synthetic-credential"
	for _, args := range [][]string{
		base[:4], base[:5], append(slices.Clone(base), "--token", marker), append(slices.Clone(base), "--bearer-stdin="+marker),
		append(slices.Clone(base), "--replay", body, "--bearer-stdin"), append(slices.Clone(base), "--allow-get", target),
		append(slices.Clone(base), "--input", input), append(slices.Clone(base), "--replay", file("large", strings.Repeat("x", (1<<20)+1))),
		{"run-http", formula, "--input", input, "--allow-get", target + "&q=" + marker, "--replay", body},
		{"run", formula, "--input", input},
	} {
		var stdout, stderr bytes.Buffer
		if code := execute(t.Context(), args, &stdout, &stderr); code == 0 || stdout.Len() != 0 || !json.Valid(stderr.Bytes()) || strings.Contains(stderr.String(), marker) {
			t.Fatal("invalid invocation emitted output or leaked data", code)
		}
	}
	// Assert parsing independently of a TLS trust store. The mismatched URL
	// must stop a well-formed token before any dial can be attempted.
	args := append(slices.Clone(base[1:]), "--bearer-stdin")
	args[4] = target + "/other"
	for _, tc := range []struct {
		token string
		code  al.Code
	}{
		{marker, al.Denied}, {marker + "\n", al.Denied}, {marker + "\r\n", al.Denied}, {"", al.Invalid},
		{marker + "\nsecond", al.Invalid}, {marker + "\n\n", al.Invalid}, {marker + " ", al.Invalid},
		{strings.Repeat("x", webdata.MaxHTTPBearerBytes+1), al.Invalid},
	} {
		got, err := runHTTPCommand(t.Context(), std.Registry(), args, strings.NewReader(tc.token))
		if got != nil || !al.Is(err, tc.code) || strings.Contains(err.Error(), marker) {
			t.Fatal("unexpected credential handling", err)
		}
	}
}
