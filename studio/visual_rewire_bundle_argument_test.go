package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestVisualRewireBundleArgumentExactScope(t *testing.T) {
	const selected = "local.selected@1.0.0"
	const sibling = "local.sibling@1.0.0"
	const source = "loom bundle 1;\r\n" +
		"def " + selected + " { loom 1; formula selected; input x: int64; input y: int64;\r\n" +
		"let work = integer.add@1.0.0(left = # русские $inputs.x\r\n $inputs.x, right = -9223372036854775808); output value = $steps.work; }\r\n" +
		"def " + sibling + " { loom 1; formula sibling; input x: int64; input y: int64;\r\n" +
		"let work = integer.add@1.0.0(left = $inputs.x, right = -9223372036854775808); output value = $steps.work; }\r\n" +
		"entry { loom 1; formula entry; input x: int64; input y: int64;\r\n" +
		"let work = " + selected + "(x = $inputs.x, y = $inputs.y); output value = $steps.work; }\r\n"
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(request al.Inputs, status int) al.Inputs {
		t.Helper()
		data, _ := json.Marshal(request)
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d vs %d, %s", w.Code, status, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	desc := call(al.Inputs{"action": "visual_describe", "formula": source, "section": selected}, 200)
	pin, bundlePin := desc["hash"], desc["rewire_bundle_sha256"]
	if bundlePin != visualBundleIdentity(source) || pin == nil {
		t.Fatal("missing exact bundle/definition pins")
	}
	entry := call(al.Inputs{"action": "visual_describe", "formula": source}, 200)
	if entry["rewire_bundle_sha256"] != nil {
		t.Fatal("entry eligible")
	}
	body := al.Inputs{"action": "visual_rewire_argument", "formula": source, "expected_plan": pin, "expected_bundle": bundlePin, "section": selected, "step": "work", "port": "left", "ref": "$inputs.y"}
	result := call(body, 200)
	expected := strings.Replace(source, "\r\n $inputs.x, right", "\r\n $inputs.y, right", 1)
	if result["formula"] != expected || result["hash"] == pin || len(result) != 2 {
		t.Fatal(result)
	}
	updated := call(al.Inputs{"action": "visual_describe", "formula": expected, "section": selected}, 200)
	if updated["hash"] != result["hash"] || updated["rewire_bundle_sha256"] == bundlePin {
		t.Fatal(updated)
	}
	body["section"] = sibling
	call(body, 422) // same step name, different compiled definition
	body["section"] = ""
	call(body, 400)
	body["section"] = "local.unknown@1.0.0"
	call(body, 422)
	body["section"] = selected
	body["formula"] = strings.Replace(source, "formula sibling;", "formula sibling; # changed unused definition trivia\r\n", 1)
	call(body, 422) // entry/selected plans unchanged, exact whole-source fence
	body["formula"] = source
	body["profile"] = "kirov-live"
	call(body, 400)
	delete(body, "profile")
	mixed := strings.Replace(source, " output value = $steps.work; }\r\n", " if checked when true then integer.add@1.0.0 else integer.multiply@1.0.0(left = 2, right = 2); output value = $steps.work; }\r\n", 1)
	desc = call(al.Inputs{"action": "visual_describe", "formula": mixed, "section": selected}, 200)
	if desc["rewire_bundle_sha256"] != nil {
		t.Fatal("selected control incorrectly eligible")
	}
	body["formula"], body["expected_bundle"], body["expected_plan"] = mixed, visualBundleIdentity(mixed), desc["hash"]
	call(body, 422)
	unsafeUnused := strings.Replace(source, "formula sibling; input x: int64; input y: int64;\r\nlet work = integer.add@1.0.0", "formula sibling; input x: int64; input y: int64;\r\nlet work = missing.in_unused@1.0.0", 1)
	body["formula"], body["expected_bundle"], body["expected_plan"] = unsafeUnused, visualBundleIdentity(unsafeUnused), pin
	call(body, 422) // even an unselected, unused definition must compile
}

func TestVisualRewireBundleOffersOnlySelectedOrdinaryHousingDefinition(t *testing.T) {
	r := std.Registry()
	if e := webdata.Register(r); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	source, _, e := replay.Fixture()
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"local.kirov_parse_pair@1.0.0", "local.m2_card@1.0.0", ""} {
		raw, _ := json.Marshal(al.Inputs{"action": "visual_describe", "formula": source, "section": key})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		wb.ServeHTTP(res, req)
		data, err := al.Decode(res.Body.Bytes())
		if res.Code != 200 || err != nil {
			t.Fatal(key, res.Code, err)
		}
		reply := data.(al.Inputs)
		if (reply["rewire_bundle_sha256"] != nil) != (key == "local.kirov_parse_pair@1.0.0") {
			t.Fatal("wrong detached definition eligibility", key)
		}
	}
}
