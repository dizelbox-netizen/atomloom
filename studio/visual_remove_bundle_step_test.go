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

func TestStudioRemoveNamedBundleSection(t *testing.T) {
	const selected = "local.selected@1.0.0"
	const other = "local.sibling@1.0.0"
	const declared = "let work = integer.add@1.0.0(left = $inputs.n, right = 9223372036854775807) after ready;"
	const front = "loom bundle 1;\r\ndef " + selected + " { loom 1; formula selected; input n: int64;\r\nlet ready = integer.add@1.0.0(left=1,right=2);\r\n" + declared + "\r\noutput value = $steps.work; # русский\r\n"
	const tail = "} # keep\r\ndef " + other + " { loom 1; formula sibling;\r\nlet work = test.spy@1.0.0(); let copy = integer.add@1.0.0(left=2,right=2); output value = $steps.work; }\r\nentry { loom 1; formula entry; input n: int64; let work = " + selected + "(n=$inputs.n); output answer = $steps.work; }"
	const unused = "let unused = test.spy@1.0.0();"
	const source = front + unused + tail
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
	req := func(s, section, pin, bp string) al.Inputs {
		return al.Inputs{"action": "visual_remove_step", "formula": s, "expected_plan": pin, "expected_bundle": bp, "section": section, "id": "unused"}
	}

	original := desc(source, selected)
	pin := original["hash"].(string)
	bundlePin := visualBundleIdentity(source)
	eligible, ok := original["remove_steps"].([]any)
	if !ok || len(eligible) != 1 || eligible[0] != "unused" ||
		original["remove_bundle_sha256"] != bundlePin || desc(source, "")["remove_bundle_sha256"] != nil {
		t.Fatal("wrong named profile")
	}
	for _, id := range []string{"ready", "work", "unknown"} {
		body := req(source, selected, pin, bundlePin)
		body["id"] = id
		call(body, 422)
	}
	call(req(source, other, pin, bundlePin), 422)
	call(req(source, "", pin, bundlePin), 400)
	call(req(source, selected, strings.Repeat("0", 64), bundlePin), 422)
	withComment := source + "\r\n# cosmetic only"
	if desc(withComment, selected)["hash"] != pin {
		t.Fatal("cosmetic edit changed semantic identity")
	}
	call(req(withComment, selected, pin, bundlePin), 422)
	reply := call(req(source, selected, pin, bundlePin), 200)
	expected := front + tail
	if reply["formula"] != expected || reply["hash"] == pin || len(reply) != 2 {
		t.Fatal("deletion touched bytes outside the unused let span")
	}
	if desc(expected, selected)["remove_bundle_sha256"] != nil {
		t.Fatal("advertised removal despite no unused let")
	}
	last := strings.Replace(source, declared, "", 1)
	last = strings.Replace(last, "output value = $steps.work; # русский", "output value = $steps.ready; # русский", 1)
	last = strings.Replace(last, unused, "", 1)
	info := desc(last, selected)
	body := req(last, selected, info["hash"].(string), visualBundleIdentity(last))
	body["id"] = "ready"
	call(body, 422)
	effectful := strings.Replace(source, unused, "let unused = test.read@1.0.0();", 1)
	call(req(effectful, selected, pin, visualBundleIdentity(effectful)), 422)
}
