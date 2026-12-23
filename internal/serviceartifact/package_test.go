package serviceartifact

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const scheduleSource = `loom 1; formula schedule_review; input state:object; input config:object;
input tick:int64; input scheduled_at:int64; output state=$inputs.state; output result=$inputs.state;`
const workerSource = `loom bundle 1;
def local.copy@1.0.0 {loom 1; formula copy; input n:int64; let copied=fixture.copy@1.0.0(n=$inputs.n); output result=$steps.copied;}
entry {loom 1; formula review; input n:int64; let final=local.copy@1.0.0(n=$inputs.n);output n=$steps.final;}`

func makeReview(t *testing.T, a al.Snapshot, source, sample string) Review {
	t.Helper()
	p, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: a})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": source, "inputs": sample})
	if e != nil {
		t.Fatal(e)
	}
	return Review{string(raw), Digest(raw), p.Hash()}
}
func TestServicePackageExactAndInert(t *testing.T) {
	var r al.Registry
	calls := 0
	for _, spec := range []al.Spec{{Name: "fixture.copy", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}, {Name: "fixture.effect", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture"}}} {
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	atoms := r.Snapshot()
	s := makeReview(t, atoms, scheduleSource, `{"state":{"n":0},"config":{},"tick":1,"scheduled_at":100}`)
	w := makeReview(t, atoms, workerSource, `{"n":-9223372036854775808}`)
	settings := Settings{2, 2, 2, "local-a"}
	raw, rep, e := Build(t.Context(), atoms, s, w, `{"n":9223372036854775807}`, `{}`, settings)
	if e != nil || calls != 0 || rep.PackageSHA != Digest(raw) || rep.Worker.Inputs["n"] != al.Int {
		t.Fatal(rep, e, calls)
	}
	x, e := Check(t.Context(), atoms, raw, rep.PackageSHA)
	if e != nil || x.Spec.Initial["n"] != int64(9223372036854775807) || x.Settings != settings || calls != 0 || !bytes.Contains(raw, []byte("9223372036854775807")) || bytes.Contains(raw, []byte("-9223372036854775808")) {
		t.Fatal(x.Report, e, calls)
	}
	if _, ok, e := textdsl.ParseBundleDocumentJSON(x.Worker); !ok || e != nil {
		t.Fatal("bundle lost", ok, e)
	}
	bad := func(raw []byte, pin string) {
		t.Helper()
		if got, e := Check(t.Context(), atoms, raw, pin); e == nil || got.Schedule != nil || calls != 0 {
			t.Fatal("accepted malformed package", e)
		}
	}
	bad(raw, strings.Repeat("0", 64))
	for _, v := range [][]byte{append(bytes.Clone(raw), ' '), []byte(strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1)),
		[]byte(strings.Replace(string(raw), `"version":1`, `"version":1,"state_dir":"evil"`, 1)),
		[]byte(strings.Replace(string(raw), "9223372036854775807", "9223372036854775808", 1)),
		[]byte(strings.Replace(string(raw), `"max_slots":2`, `"max_slots":33`, 1)),
		[]byte(strings.Replace(string(raw), `"fixture.copy@1.0.0"`, `"fixture.effect@1.0.0"`, 1)),
		append(bytes.Clone(raw), 0xff), bytes.Repeat([]byte("x"), MaxPackageBytes+1)} {
		bad(v, Digest(v))
	}
	refuse := func(s, w Review, initial, config string, settings Settings) {
		t.Helper()
		if b, _, e := Build(t.Context(), atoms, s, w, initial, config, settings); e == nil || b != nil || calls != 0 {
			t.Fatal("accepted malformed inputs", e)
		}
	}
	for _, i := range []string{`{"n":1,"n":2}`, `{"n":1.1}`, `{"n":9223372036854775808}`, `[]`, `null`, string([]byte{0xff}), strings.Repeat("x", MaxObjectBytes+1)} {
		refuse(s, w, i, "{}", settings)
	}
	sbad := s
	sbad.Workspace += " "
	refuse(sbad, w, "{}", "{}", settings)
	sbad.WorkspaceSHA = Digest([]byte(sbad.Workspace))
	sbad.PlanSHA = strings.Repeat("0", 64)
	refuse(sbad, w, "{}", "{}", settings)
	sbad = s
	sbad.Workspace = strings.Replace(sbad.Workspace, `"version":1`, `"version":1,"path":"foreign"`, 1)
	sbad.WorkspaceSHA = Digest([]byte(sbad.Workspace))
	refuse(sbad, w, "{}", "{}", settings)
	wbad := w
	wbad.Workspace = strings.ReplaceAll(wbad.Workspace, "fixture.copy", "fixture.effect")
	wbad.WorkspaceSHA = Digest([]byte(wbad.Workspace))
	refuse(s, wbad, "{}", "{}", settings)
	// Raw data and every interpreted source/sample boundary reject lone
	// surrogates rather than letting the core decoder replace them.
	for _, x := range []string{`{"x":"\ud800"}`, `{"x":"\udc00"}`} {
		refuse(s, w, x, "{}", settings)
		refuse(s, w, "{}", x, settings)
	}
	for _, x := range []string{`{"n":1,"x":"\ud800"}`, `{"n":1,"x":"\udc00"}`} {
		wb := makeReview(t, atoms, workerSource, x)
		refuse(s, wb, "{}", "{}", settings)
	}
	for _, literal := range []string{`"\ud800"`, `"\udc00"`} {
		badSource := `loom 1; formula worker; input n:int64; output n=$inputs.n; output note=` + literal + ";"
		wb := makeReview(t, atoms, badSource, `{"n":1}`)
		refuse(s, wb, "{}", "{}", settings)
		jsonSource := `{"schema":1,"name":"worker","inputs":{"n":"int64"},"steps":[],"outputs":{"n":{"ref":"inputs.n"},"note":{"value":` + literal + `}}}`
		wb = makeReview(t, atoms, jsonSource, `{"n":1}`)
		refuse(s, wb, "{}", "{}", settings)
	}
	validSource := `loom 1; # " \ud800 in comment
formula worker; input n:int64; output n=$inputs.n; output note="\ud83d\ude00"; output slash="\\ud800";`
	well := makeReview(t, atoms, validSource, `{"n":1}`)
	validPackage, vr, e := Build(t.Context(), atoms, s, well, `{"n":9223372036854775807,"a":"\ud83d\ude00","b":"�","c":"\\ud800"}`, "{}", settings)
	if e != nil {
		t.Fatal(e)
	}
	validChecked, e := Check(t.Context(), atoms, validPackage, vr.PackageSHA)
	if e != nil || validChecked.Spec.Initial["a"] != "😀" || validChecked.Spec.Initial["b"] != "�" || validChecked.Spec.Initial["c"] != `\ud800` {
		t.Fatal(validChecked.Spec.Initial, e)
	}
	cfg := settings
	cfg.MaxSlots = 33
	refuse(s, w, "{}", "{}", cfg)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, e := Build(ctx, atoms, s, w, "{}", "{}", settings); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
}
