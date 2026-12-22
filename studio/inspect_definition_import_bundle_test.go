package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioNestedDefinitionImport(t *testing.T) {
	var atoms al.Registry
	wb := &local{snapshot: atoms.Snapshot(), slots: make(chan struct{}, 1)}
	const origin = "http://127.0.0.1:7071"
	const lower = "def local.lower@1.0.0 { loom 1; formula lower; output value=-9223372036854775808; }"
	const upper = "def local.upper@1.0.0 { loom 1; formula upper; output value=9223372036854775807; }"
	const source = "loom bundle 1;\n# Привет\n"+lower+"\n"+upper+"\n"+
		"entry { loom 1; formula bound; input up:bool; if p when $inputs.up then local.upper@1.0.0 else local.lower@1.0.0(); output result=$steps.p; }"
	const destination = "loom bundle 1; entry { loom 1; formula root; output value=1; } # final comment"
	const op = "local.bounds@2.0.0"
	post := func(v al.Inputs, status int, origins ...string) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, origin+"/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, origin := range origins {
			req.Header.Add("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("HTTP %d, want %d; %s", w.Code, status, w.Body.String())
		}
		return w
	}
	meta := al.Inputs{"action": "inspect_definition_import_bundle", "definition": source}
	w := post(meta, 200, origin)
	var reply struct {
		Source string   `json:"source_sha256"`
		Plan   string   `json:"definition_plan_sha256"`
		In     al.Ports `json:"inputs"`
		Out    al.Ports `json:"outputs"`
		Spans  []struct {
			Key   string `json:"key"`
			Start int    `json:"start"`
			End   int    `json:"end"`
		} `json:"sections"`
	}
	closed, err := al.Decode(w.Body.Bytes())
	if err != nil || len(closed.(al.Inputs)) != 5 || json.Unmarshal(w.Body.Bytes(), &reply) != nil ||
		reply.Source != visualBundleIdentity(source) || len(reply.Spans) != 3 || reply.In["up"] != al.Bool ||
		reply.Out["result"] != al.Object || strings.Contains(w.Body.String(), "Привет") {
		t.Fatal("invalid detached review metadata")
	}
	if reply.Spans[0].Start != strings.Index(source, "{")+1 ||
		source[reply.Spans[0].Start:reply.Spans[0].End] != " loom 1; formula lower; output value=-9223372036854775808; " {
		t.Fatal("native span must use byte indices")
	}
	base := al.Compiler{Atoms: wb.snapshot}
	entry, err := textdsl.CompileWorkflowDocument([]byte(destination), base)
	if err != nil {
		t.Fatal(err)
	}
	wants := destination
	for _, s := range reply.Spans {
		key := s.Key
		if key == "" {
			key = op
		}
		wants += "\ndef " + key + " {\n" + source[s.Start:s.End] + "\n}\n"
	}
	body := al.Inputs{"action": "prepare_definition_import_bundle", "bundle": destination,
		"definition": source, "expected_bundle": visualBundleIdentity(destination), "expected_entry": entry.Hash(),
		"expected_source": reply.Source, "expected_definition": reply.Plan, "operation": op}
	wire := post(body, 200, origin)
	var draft textdsl.DefinitionImport
	if err := json.Unmarshal(wire.Body.Bytes(), &draft); err != nil || draft.Formula != wants ||
		draft.EntryPlan != entry.Hash() || draft.DefinitionPlan != reply.Plan || draft.Operation != op {
		t.Fatalf("did not return exact natively prepared append: %v", err)
	}
	body["action"] = "prepare_definition_import"
	post(body, 422, origin)
	body["action"] = "prepare_definition_import_bundle"
	body["expected_definition"] = strings.Repeat("0", 64)
	post(body, 422, origin)
	post(meta, 403, origin, origin)
	post(meta, 403)
	post(meta, 403, "http://127.0.0.1:7072")
	meta["sample"] = "not admitted"
	post(meta, 400, origin)
	delete(meta, "sample")
	meta["definition"] = source + "\ndef local.unused@1.0.0 { loom 1; formula unused; output n=0; }"
	post(meta, 422, origin)
	meta["definition"] = strings.ReplaceAll(source, "\n", "\r\n")
	post(meta, 400, origin)
}
