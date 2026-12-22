package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioInsertNamedAtomExactTypedChoice(t *testing.T) {
	const selected = "local.selected@1.0.0"
	const other = "local.sibling@1.0.0"
	const declared = "let work = integer.add@1.0.0(left = $inputs.n, right = 9223372036854775807) after ready;"
	const front = "loom bundle 1;\r\ndef " + selected + " { loom 1; formula selected; input n: int64; input alternate: int64; input label: string;\r\nlet ready = integer.add@1.0.0(left=1,right=2);\r\n" + declared + "\r\n  \toutput value = $steps.work; # русский\r\n"
	const tail = "} # keep\r\ndef " + other + " { loom 1; formula sibling;\r\nlet work = test.spy@1.0.0(); let copy = integer.add@1.0.0(left=2,right=2); output value = $steps.work; }\r\nentry { loom 1; formula entry; input n: int64; let work = " + selected + "(n=$inputs.n,alternate=4,label=\"fixture\"); output answer = $steps.work; }"
	const source = front + tail
	calls := 0
	r := std.Registry()
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		spec := al.Spec{Name: "test.spy", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: effect}
		if effect == al.Read {
			spec.Name = "test.read"
			spec.Capabilities = []string{"test.read"}
		}
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(11), nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	call := func(body al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || calls != 0 {
			t.Fatalf("status %d want %d calls=%d: %s", w.Code, status, calls, w.Body.String())
		}
		res, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return res.(al.Inputs)
	}
	desc := func(s, section string) al.Inputs {
		return call(al.Inputs{"action": "visual_describe", "formula": s, "section": section}, 200)
	}

	original := desc(source, selected)
	if original["insert_bundle_sha256"] != visualBundleIdentity(source) || original["remove_steps"] != nil {
		t.Fatal("insert metadata should not depend on removal")
	}
	request := func(bind al.Inputs) al.Inputs {
		return al.Inputs{"action": "visual_insert_named_atom", "formula": source, "section": selected,
			"expected_plan": original["hash"], "expected_bundle": original["insert_bundle_sha256"],
			"id": "copy", "operation": "integer.add@1.0.0", "bindings": bind}
	}
	good := al.Inputs{"left": "inputs.alternate", "right": "steps.ready"}
	for _, bad := range []al.Inputs{
		{"left": "inputs.label", "right": "steps.ready"},
		{"left": "inputs.alternate", "right": "steps.copy"},
		{"left": "inputs.alternate"},
		{"left": "inputs.alternate", "right": "steps.ready", "extra": "inputs.n"},
	} {
		call(request(bad), 422)
	}
	for key, value := range map[string]string{
		"id": "ready", "operation": "test.read@1.0.0", "section": other, "expected_bundle": strings.Repeat("0", 64),
		"formula": source + " # edited",
	} {
		q := request(good)
		q[key] = value
		call(q, 422)
	}
	out := call(request(good), 200)
	want := strings.Replace(source, "output value = $steps.work; # русский", "let copy = integer.add@1.0.0(left = $inputs.alternate, right = $steps.ready);\r\n  \toutput value = $steps.work; # русский", 1)
	if out["formula"] != want || out["hash"] == original["hash"] || len(out) != 2 {
		t.Fatal("unexpected edited source")
	}
	lf := strings.ReplaceAll(source, "\r\n", "\n")
	lf = strings.Replace(lf, "  \toutput", "\t\toutput", 1)
	lfWant := strings.ReplaceAll(want, "\r\n", "\n")
	lfWant = strings.ReplaceAll(lfWant, "  \t", "\t\t")
	lfInfo := desc(lf, selected)
	lfReq := request(good)
	lfReq["formula"], lfReq["expected_bundle"], lfReq["expected_plan"] = lf, lfInfo["insert_bundle_sha256"], lfInfo["hash"]
	if call(lfReq, 200)["formula"] != lfWant {
		t.Fatal("LF/tab indentation changed")
	}
	inline := strings.Replace(lf, "\n\t\toutput", " output", 1)
	inlineInfo := desc(inline, selected)
	if inlineInfo["insert_bundle_sha256"] != nil {
		t.Fatal("inline output advertised")
	}
	lfReq["formula"], lfReq["expected_bundle"] = inline, visualBundleIdentity(inline)
	call(lfReq, 422)

}
