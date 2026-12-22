package textdsl

import (
	"bytes"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRenameInputPreservesExactUnrelatedBytes(t *testing.T) {
	const original = `loom 1;
formula input_edit;
# Живой комментарий $inputs.ready
input # оставьте этот комментарий
 ready: bool;
input ready2: bool;
let ready = logic.not@1.0.0(a = $inputs.ready2);
if check when $inputs.ready then logic.not@1.0.0 else logic.not@1.0.0(a = $inputs.ready);
output ready = $steps.ready;
output direct = $inputs.ready;
output note = {"literal":"$inputs.ready","number":9223372036854775807};
`
	const expected = `loom 1;
formula input_edit;
# Живой комментарий $inputs.ready
input # оставьте этот комментарий
 enabled: bool;
input ready2: bool;
let ready = logic.not@1.0.0(a = $inputs.ready2);
if check when $inputs.enabled then logic.not@1.0.0 else logic.not@1.0.0(a = $inputs.enabled);
output ready = $steps.ready;
output direct = $inputs.enabled;
output note = {"literal":"$inputs.ready","number":9223372036854775807};
`
	old := []byte(original)
	got, e := RenameInput(old, "ready", "enabled")
	if e != nil || !bytes.Equal(got, []byte(expected)) || !bytes.Equal(old, []byte(original)) {
		t.Fatalf("%v %s", e, got)
	}
	if f, e := Parse(got); e != nil || f.Inputs["enabled"] != al.Bool || f.Inputs["ready"] != "" {
		t.Fatal(e, f.Inputs)
	}
	for _, tc := range []struct {
		old, new string
		code     al.Code
	}{
		{"ready", "ready2", al.Conflict}, {"missing", "enabled", al.Invalid}, {"ready", "ready", al.Invalid}, {"ready", "é", al.Invalid},
	} {
		if result, e := RenameInput(old, tc.old, tc.new); result != nil || !al.Is(e, tc.code) {
			t.Fatal(tc, e)
		}
	}
	if _, e = RenameInput([]byte("loom bundle 1; entry { "+original+"}"), "ready", "enabled"); e == nil {
		t.Fatal("accepted bundle")
	}
	capped := append(append([]byte(nil), old...), '#')
	capped = append(capped, strings.Repeat(" ", MaxBytes-len(capped))...)
	if _, e = RenameInput(capped, "ready", "enabled"); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
