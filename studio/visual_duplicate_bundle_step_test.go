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
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioDuplicateNamedBundleSection(t *testing.T) {
	const selected = "local.selected@1.0.0"
	const other = "local.sibling@1.0.0"
	const declared = "let work = integer.add@1.0.0(left = $inputs.n, right = 9223372036854775807) after ready;"
	const front = "loom bundle 1;\r\ndef " + selected + " { loom 1; formula selected; input n: int64;\r\nlet ready = integer.add@1.0.0(left=1,right=2);\r\n" + declared + "\r\noutput value = $steps.work; # русский\r\n"
	const tail = "} # keep\r\ndef " + other + " { loom 1; formula sibling;\r\nlet work = test.spy@1.0.0(); let copy = integer.add@1.0.0(left=2,right=2); output value = $steps.work; }\r\nentry { loom 1; formula entry; input n: int64; let work = " + selected + "(n=$inputs.n); output answer = $steps.work; }"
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
		return al.Inputs{"action": "visual_duplicate_step", "formula": s, "expected_plan": pin, "expected_bundle": bp, "section": section, "id": "work", "new": "copy"}
	}
	original := desc(source, selected)
	pin := original["hash"].(string)
	bundlePin := visualBundleIdentity(source)
	if original["duplicate_bundle_sha256"] != bundlePin || original["duplicate_steps"] != nil || desc(source, "")["duplicate_bundle_sha256"] != nil {
		t.Fatal("wrong profile")
	}
	response := call(req(source, selected, pin, bundlePin), 200)
	expected := front + "\n" + strings.Replace(declared, "let work", "let copy", 1) + "\n" + tail
	if response["formula"] != expected || response["hash"] == pin || len(response) != 2 {
		t.Fatal("not exact section-only change")
	}
	info := desc(expected, selected)
	if info["hash"] != response["hash"] || info["duplicate_bundle_sha256"] != visualBundleIdentity(expected) {
		t.Fatal("wrong new pins")
	}
	b, e := textdsl.ParseBundle([]byte(expected))
	if e != nil {
		t.Fatal(e)
	}
	plan, e := b.Compile(al.Compiler{Atoms: wb.snapshot})
	if e != nil {
		t.Fatal(e)
	}
	result, e := plan.Execute(t.Context(), al.Inputs{"n": int64(0)}, al.Limits{})
	answer, ok := result["answer"].(al.Inputs)
	if e != nil || !ok || answer["value"] != int64(9223372036854775807) || calls != 0 {
		t.Fatalf("wrong native execution: %v", e)
	}
	if res := call(req(strings.Replace(source, "formula sibling;", "formula sibling; ", 1), selected, pin, bundlePin), 422); res["error"].(al.Inputs)["stage"] != "duplicate_step_stale" {
		t.Fatal("byte-only sibling change incorrectly admitted")
	}
	call(req(source, other, pin, bundlePin), 422)
	call(req(source, other, desc(source, other)["hash"].(string), bundlePin), 422)
	call(req(source, "local.absent@1.0.0", pin, bundlePin), 422)
	call(req(source, "", pin, bundlePin), 400)
	profile := req(source, selected, pin, bundlePin)
	profile["profile"] = "kirov-live"
	call(profile, 400)
	bad := strings.Replace(source, "test.spy", "test.read", 1)
	call(req(bad, selected, pin, visualBundleIdentity(bad)), 422)
	control := strings.Replace(source, "let ready =", "timeout ready within_ms 80 then", 1)
	if d := desc(control, selected); d["duplicate_bundle_sha256"] != nil {
		t.Fatal("selected control is eligible")
	} else {
		call(req(control, selected, d["hash"].(string), visualBundleIdentity(control)), 422)
	}
	siblingControl := strings.Replace(source, "let copy =", "timeout copy within_ms 80 then", 1)
	if d := desc(siblingControl, selected); d["duplicate_bundle_sha256"] != visualBundleIdentity(siblingControl) {
		t.Fatal("pure sibling control blocked")
	}
}
