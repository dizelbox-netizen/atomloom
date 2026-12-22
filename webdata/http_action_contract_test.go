package webdata

import (
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// Two independent reads may be dispatched in plan order. A mutation must
// depend on both, and a scheduling edge is insufficient for verification.
func TestHTTPActionRequiresObservationData(t *testing.T) {
	const source = `loom 1;
formula publish;
input url: string;
input payload: object;
let account = http.get@1.0.0(url = $inputs.url);
let before = http.get@1.0.0(url = $inputs.url);
let pending = logic.equal_string@1.0.0(a = $steps.before, b = "pending");
let publish = http.post_json_if@1.0.0(url = $inputs.url, body = $inputs.payload, enabled = $steps.pending) after account;
let fresh = http.get@1.0.0(url = $inputs.url) after publish;
let complete = logic.equal_string@1.0.0(a = $steps.fresh, b = "done") after fresh;
output verified = $steps.complete;`
	const url = "https://service.invalid/status"
	payload := al.Inputs{"active": true}
	input := al.Inputs{"url": url, "payload": payload}
	run := func(document string, body al.Inputs) (HTTPActionResult, error) {
		return RunHTTPAction(t.Context(), sequenceRegistry(t), []byte(document), input, HTTPActionOptions{
			Gets:   []HTTPGet{{"account", url}, {"before", url}, {"fresh", url}},
			Post:   HTTPPost{"publish", url, body},
			Replay: []HTTPReply{{"account", "owner"}, {"before", "pending"}, {"fresh", "done"}},
		})
	}
	result, err := run(source, payload)
	if err != nil || result.Delivery != "simulated" || result.Outputs["verified"] != true {
		t.Fatal(result, err)
	}
	for _, edit := range [][2]string{
		{" after account", ""},
		{" after publish", ""},
		{"a = $steps.fresh", "a = $steps.before"},
		{"verified = $steps.complete", "verified = $steps.pending"},
		{"verified = $steps.complete", "verified = $steps.fresh"},
		{"verified = $steps.complete", "verified = true"},
	} {
		doc := strings.Replace(source, edit[0], edit[1], 1)
		if doc == source {
			t.Fatal(edit)
		}
		if out, err := run(doc, payload); err == nil || out.Outputs != nil || out.Delivery != "" {
			t.Fatal(edit, out, err)
		}
	}
	// A transport grant must compare JSON types, even when a client language
	// treats 1 and true as equal values.
	if _, err = run(source, al.Inputs{"active": int64(1)}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}
