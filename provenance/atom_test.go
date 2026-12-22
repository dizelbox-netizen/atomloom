package provenance

import (
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSourceInventoryAtomRunsAsPureTypedFormula(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	atom, ok := s.Lookup("source.inventory@1.0.0")
	if !ok || atom.Effect != al.Pure || len(atom.Capabilities) != 0 || atom.Output != al.Object {
		t.Fatalf("invalid stock contract %#v", atom)
	}
	formula := al.New("source_fixture",
		al.Ports{"policy": al.String, "manifest": al.String, "manifest_sha256": al.String, "evidence": al.Records})
	formula.Outputs["inventory"] = formula.Add("gate", atom.Key(),
		al.Args{"policy": al.Ref("inputs.policy"), "manifest": al.Ref("inputs.manifest"),
			"manifest_sha256": al.Ref("inputs.manifest_sha256"), "evidence": al.Ref("inputs.evidence")})
	p, e := al.Compile(s, formula)
	if e != nil {
		t.Fatal(e)
	}
	data := "station,city\r\na,Казань\r\n"
	policy := sourcePolicy{Schema: 1, Origins: []string{"https://archive.example"}, Formats: []string{"csv"},
		Coverage: sourceInterval{100, 200}, Reference: 260, MaxAge: 40}
	manifest := sourceManifest{Schema: 1, Sources: []sourceRecord{
		{"sensor", "https://archive.example", "csv", "v1", 220, sourceInterval{100, 200}, sourceDigest([]byte(data))},
	}}
	raw := sourceTestBytes(t, manifest)
	run := func(text string, extra bool) (al.Inputs, error) {
		row := al.Inputs{"id": "sensor", "text": text}
		if extra {
			row["path"] = "ignored never"
		}
		return p.Execute(t.Context(), al.Inputs{"policy": string(sourceTestBytes(t, policy)), "manifest": string(raw),
			"manifest_sha256": sourceDigest(raw), "evidence": []any{row}}, al.Limits{})
	}
	out, e := run(data, false)
	if e != nil {
		t.Fatal(e)
	}
	got := out["inventory"].(al.Inputs)
	sources := got["sources"].([]any)
	if got["ready"] != int64(1) || len(sources) != 1 ||
		sources[0].(al.Inputs)["proof"] != "verified_local_bytes" || sources[0].(al.Inputs)["ready"] != true {
		t.Fatalf("unexpected inventory: %#v", got)
	}
	out, e = run("station,city\na,Казань\n", false)
	if e != nil || out["inventory"].(al.Inputs)["ready"] != int64(0) ||
		out["inventory"].(al.Inputs)["sources"].([]any)[0].(al.Inputs)["proof"] != "digest_mismatch" {
		t.Fatalf("changed newline bytes not detected: %#v, %v", out, e)
	}
	if out, e = run(data, true); !al.Is(e, al.Invalid) || out != nil {
		t.Fatalf("unexpected evidence shape accepted: %#v %v", out, e)
	}
}
