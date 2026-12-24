package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStructuralCrossoverCLI(t *testing.T) {
	dir := t.TempDir()
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	r := []byte(`loom 1; formula receiver; input x:int64; let a=integer.add@1.0.0(left=$inputs.x,right=1); let z=integer.multiply@1.0.0(left=$steps.a,right=3); output result=$steps.z;`)
	d := []byte(`loom 1; formula donor; input u:int64; let lower=integer.add@1.0.0(left=$inputs.u,right=-2); let upper=integer.add@1.0.0(left=$inputs.u,right=4); let p=integer.multiply@1.0.0(left=$steps.lower,right=$steps.upper); output result=$steps.p;`)
	compile := func(b []byte) *al.Plan {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(b, al.Compiler{Atoms: std.Registry().Snapshot()})
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	rp, dp := compile(r), compile(d)
	allow := []string{"integer.add@1.0.0", "integer.multiply@1.0.0"}
	q, e := json.Marshal(lab.CrossoverRequest{Schema: 1, ReceiverPlan: rp.Hash(), DonorPlan: dp.Hash(), ReceiverContract: lab.DraftContract{Description: "receiver", Inputs: rp.Inputs(), Outputs: rp.Explain().Outputs, Allow: allow}, DonorContract: lab.DraftContract{Description: "donor", Inputs: dp.Inputs(), Outputs: dp.Explain().Outputs, Allow: allow}, Target: "a", DonorOutput: "result", Bindings: map[string]string{"u": "inputs.x"}})
	if e != nil {
		t.Fatal(e)
	}
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	out := filepath.Join(dir, "child.json")
	args := []string{"structural-crossover", write("receiver.loom", r), "--expect-receiver", hash(r), "--donor", write("donor.loom", d), "--expect-donor", hash(d), "--request", write("request.json", q), "--expect-request", hash(q), "--out", out}
	run := func(want int, args []string) []byte {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if got := execute(t.Context(), args, &stdout, &stderr); got != want || want == 0 && stderr.Len() != 0 || want != 0 && stdout.Len() != 0 {
			t.Fatal(got, stdout.String(), stderr.String())
		}
		return stdout.Bytes()
	}
	// Each wrong pin rejects before publication.
	for _, i := range []int{3, 7, 11} {
		bad := slices.Clone(args)
		bad[i] = strings.Repeat("0", 64)
		run(1, bad)
		if _, e := os.Stat(out); !os.IsNotExist(e) {
			t.Fatal("stale pin published", e)
		}
	}
	var report lab.CrossoverReport
	if e := json.Unmarshal(run(0, args), &report); e != nil {
		t.Fatal(e)
	}
	child := read(out)
	if report.FormulaJSON != string(child) || report.FormulaSHA256 != hash(child) || report.Status != "unscored_crossover" {
		t.Fatal(report)
	}
	p := compile(child)
	if p.Hash() != report.PlanSHA256 {
		t.Fatal("plan drift")
	}
	run(1, args)
	if !bytes.Equal(child, read(out)) {
		t.Fatal("overwrote existing child")
	}
	// Independently authored expected values; dispatch explicitly after prepare.
	for _, x := range []int64{-4, -1, 0, 2, 10} {
		v, e := p.Run(t.Context(), al.Inputs{"x": x})
		if e != nil || len(v) != 1 || v["result"] != (x-2)*(x+4)*3 {
			t.Fatal(x, v, e)
		}
	}
}
