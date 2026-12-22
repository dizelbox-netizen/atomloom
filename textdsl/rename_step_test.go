package textdsl_test

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestRenameStepPreservesSourceAndNativeResult(t *testing.T) {
	const original = `loom 1;
formula step_edit;
# Комментарий $steps.ready
input ready: bool;
let # ready must stay here
 ready = logic.not@1.0.0(a = $inputs.ready);
let ready2 = logic.not@1.0.0(a = $inputs.ready) after # ready must stay here
 ready;
let echo = logic.not@1.0.0(a = $steps.ready) after ready2, # and ready stays here
 ready;
assert checked when $steps.ready then logic.not@1.0.0(a = $steps.ready) after ready;
output ready = $steps.checked;
output direct = $steps.ready;
output same_input = $inputs.ready;
output note = {"literal":"$steps.ready","number":9223372036854775807};
`
	const expected = `loom 1;
formula step_edit;
# Комментарий $steps.ready
input ready: bool;
let # ready must stay here
 enabled = logic.not@1.0.0(a = $inputs.ready);
let ready2 = logic.not@1.0.0(a = $inputs.ready) after # ready must stay here
 enabled;
let echo = logic.not@1.0.0(a = $steps.enabled) after ready2, # and ready stays here
 enabled;
assert checked when $steps.enabled then logic.not@1.0.0(a = $steps.enabled) after enabled;
output ready = $steps.checked;
output direct = $steps.enabled;
output same_input = $inputs.ready;
output note = {"literal":"$steps.ready","number":9223372036854775807};
`
	crlf := func(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }
	source := crlf(original)
	got, e := textdsl.RenameStep(source, "ready", "enabled")
	if e != nil || !bytes.Equal(got, crlf(expected)) || !bytes.Equal(source, crlf(original)) {
		t.Fatalf("rename failed or changed unrelated bytes: %v\n%s", e, got)
	}
	compile := func(raw []byte) *al.Plan {
		t.Helper()
		f, e := textdsl.Parse(raw)
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(std.Registry().Snapshot(), f)
		if e != nil {
			t.Fatal(e)
		}
		if e = p.RequirePure(); e != nil {
			t.Fatal(e)
		}
		return p
	}
	before, after := compile(source), compile(got)
	if before.Hash() == after.Hash() {
		t.Fatal("edited IDs unexpectedly preserved plan identity")
	}
	oracle := al.Inputs{"ready": false, "direct": true, "same_input": false,
		"note": al.Inputs{"literal": "$steps.ready", "number": int64(9223372036854775807)}}
	for _, p := range []*al.Plan{before, after} {
		out, e := p.Execute(context.Background(), al.Inputs{"ready": false}, al.Limits{})
		if e != nil || !reflect.DeepEqual(out, oracle) {
			t.Fatal(out, e)
		}
	}
	for _, tc := range []struct {
		old, new string
		code     al.Code
	}{
		{"ready", "ready2", al.Conflict}, {"absent", "ready2", al.Invalid},
		{"ready", "ready", al.Invalid}, {"ready", "é", al.Invalid},
	} {
		if out, e := textdsl.RenameStep(source, tc.old, tc.new); out != nil || !al.Is(e, tc.code) {
			t.Fatal(tc, e)
		}
	}
	for _, invalid := range []string{`{"schema":1}`, "loom bundle 1; entry { " + original + " }"} {
		if out, e := textdsl.RenameStep([]byte(invalid), "ready", "enabled"); out != nil || e == nil {
			t.Fatal("non-flat source accepted")
		}
	}
	big := append(append([]byte(nil), source...), '#')
	big = append(big, strings.Repeat(" ", textdsl.MaxBytes-len(big))...)
	if out, e := textdsl.RenameStep(big, "ready", "enabled"); out != nil || !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
