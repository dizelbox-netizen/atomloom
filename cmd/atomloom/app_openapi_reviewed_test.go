package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAppOpenAPIReviewedInput(t *testing.T) {
	dir := t.TempDir()
	appPath, lockPath, schemaPath := filepath.Join(dir, "app.json"), filepath.Join(dir, "lock.json"), filepath.Join(dir, "schema.json")
	put := func(path string, raw []byte) {
		t.Helper()
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	put(appPath, []byte(`{"schema":1,"name":"typed","operations":{"fixture.typed@1.0.0":{"schema":1,"name":"typed","inputs":{"rows":"records","other":"array"},"steps":[],"outputs":{"result":{"ref":"inputs.rows"}}}},"routes":[{"method":"POST","path":"/typed","format":"json","use":"fixture.typed@1.0.0","output":"result"}]}`))
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		rc := execute(t.Context(), args, &out, &stderr)
		if want == "" {
			if rc != 0 || stderr.Len() != 0 {
				t.Fatalf("unexpected CLI failure %d: %s", rc, &stderr)
			}
		} else {
			var envelope map[string]any
			if rc != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &envelope) != nil || envelope["code"] != string(want) {
				t.Fatalf("wanted %s without output, got exit %d / %s / %s", want, rc, &out, &stderr)
			}
		}
		return out.Bytes()
	}
	lock := call("", "app-lock", appPath)
	put(lockPath, lock)
	base := []string{"app-openapi", appPath, "--lock", lockPath, "--lock-sha256", appShadowSHA(lock), "--operation-ids"}
	old := call("", base...)
	var plain map[string]any
	if e := json.Unmarshal(old, &plain); e != nil {
		t.Fatal(e)
	}
	op := func(doc map[string]any) map[string]any {
		return doc["paths"].(map[string]any)["/typed"].(map[string]any)["post"].(map[string]any)
	}
	pin := op(plain)["x-atomloom-plan-sha256"].(string)
	side := `{"schema":1,"method":"POST","path":"/typed","plan_sha256":"` + pin + `","ports":{"rows":{"fields":{"value":"int64","verified":"bool"}}}}`
	with := func(body string, want al.Code, p string) []byte {
		raw := []byte(body)
		put(schemaPath, raw)
		if p == "" {
			p = appShadowSHA(raw)
		}
		return call(want, append(append([]string{}, base...), "--reviewed-input-schema", schemaPath, p)...)
	}
	projection := with(side, "", "")
	detail, e := al.Decode(projection)
	if e != nil {
		t.Fatal(e)
	}
	paths := detail.(al.Inputs)["paths"].(al.Inputs)
	ext := paths["/typed"].(al.Inputs)["post"].(al.Inputs)["x-atomloom-reviewed-input-schema"].(al.Inputs)
	rawExt, _ := json.Marshal(ext)
	for _, token := range []string{`"required":["value","verified"]`, `"additionalProperties":false`, `"minimum":-9223372036854775808`, `"maximum":9223372036854775807`, `"format":"int64"`, `"verified":{"type":"boolean"}`} {
		if !bytes.Contains(rawExt, []byte(token)) {
			t.Fatalf("missing %s in %s", token, rawExt)
		}
	}
	var reviewed map[string]json.RawMessage
	if e = json.Unmarshal(projection, &reviewed); e != nil {
		t.Fatal(e)
	}
	// Removing just the new member preserves the old encoded OpenAPI document.
	marker := []byte(`,"x-atomloom-reviewed-input-schema":` + string(rawExt))
	if !bytes.Contains(projection, marker) || !bytes.Equal(bytes.Replace(projection, marker, nil, 1), old) {
		t.Fatal("metadata changed existing OpenAPI bytes")
	}
	for _, tc := range []struct {
		body string
		code al.Code
	}{
		{strings.Replace(side, `"rows"`, `"other"`, 1), al.Conflict},
		{strings.Replace(side, `"/typed"`, `"/wrong"`, 1), al.Conflict},
		{strings.Replace(side, pin, strings.Repeat("0", 64), 1), al.Conflict},
		{strings.Replace(side, `"value":"int64"`, `"value":"int64","value":"bool"`, 1), al.Invalid},
		{strings.Replace(side, `"value":"int64"`, `"value":"money"`, 1), al.Invalid},
		{side[:len(side)-1], al.Invalid},
	} {
		with(tc.body, tc.code, "")
	}
	with(side, al.Conflict, strings.Repeat("0", 64))
	base[5] = strings.Repeat("0", 64)
	// Lock refusal precedes touching the missing sidecar.
	call(al.Conflict, append(base, "--reviewed-input-schema", filepath.Join(dir, "absent"), appShadowSHA([]byte(side)))...)
}
