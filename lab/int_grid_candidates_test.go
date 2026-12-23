package lab

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestIntGridCandidatesExactFixture(t *testing.T) {
	read := func(n string) []byte {
		b, e := os.ReadFile("../examples/int-literal-grid-candidates/" + n)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	base, req := read("base.json"), read("request.json")
	s := std.Registry().Snapshot()
	report, e := GenerateIntGridCandidates(t.Context(), s, base, chainDigest(base), req, chainDigest(req))
	if e != nil || len(report.Candidates) != 4 {
		t.Fatal(report, e)
	}
	if report.Axes[0].Step != "scaled" || report.Axes[1].Step != "shifted" {
		t.Fatal(report.Axes)
	}
	oracle := [][2]int64{{2, -1}, {2, 1}, {3, -1}, {3, 1}}
	for i, c := range report.Candidates {
		if c.Values != oracle[i] || chainDigest([]byte(c.FormulaJSON)) != c.FormulaSHA256 || c.PlanSHA256 == report.IncumbentPlan {
			t.Fatal(c)
		}
		v, e := al.Decode(base)
		if e != nil {
			t.Fatal(e)
		}
		want := v.(al.Inputs)
		steps := want["steps"].([]any)
		for j, v := range oracle[i] {
			args := steps[j].(al.Inputs)["with"].(al.Inputs)
			args["right"].(al.Inputs)["value"] = v
		}
		got, e := al.Decode([]byte(c.FormulaJSON))
		if e != nil || !reflect.DeepEqual(want, got) {
			t.Fatal("non-target mutation", got, e)
		}
		p, e := al.Parse([]byte(c.FormulaJSON))
		if e != nil {
			t.Fatal(e)
		}
		plan, e := al.Compile(s, p)
		if e != nil || plan.Hash() != c.PlanSHA256 {
			t.Fatal(e)
		}
	}
	// Wrong base/request pins and limit refuse an entire report.
	fail := func(base []byte, bpin string, req []byte, rpin string, c al.Code) {
		t.Helper()
		got, e := GenerateIntGridCandidates(t.Context(), s, base, bpin, req, rpin)
		if al.CodeOf(e) != c || !reflect.DeepEqual(got, IntGridCandidateReport{}) {
			t.Fatal(c, e, got)
		}
	}
	fail(base, strings.Repeat("0", 64), req, chainDigest(req), al.Conflict)
	fail(base, chainDigest(base), req, strings.Repeat("0", 64), al.Conflict)
	for _, x := range []struct {
		raw  string
		code al.Code
	}{
		{strings.Replace(string(req), `"max_candidates": 4`, `"max_candidates": 3`, 1), al.Limit},
		{strings.Replace(string(req), `"schema": 1`, `"schema": 1,"schema":1`, 1), al.Invalid},
		{strings.Replace(string(req), `"fictional"`, `"\ud800"`, 1), al.Invalid}, // an exact surrogate draft below
	} {
		if x.raw == string(req) {
			continue
		}
		fail(base, chainDigest(base), []byte(x.raw), chainDigest([]byte(x.raw)), x.code)
	}
	bad := strings.Replace(string(req), `"Fictional affine measurement adjustment, exact integer units"`, `"\ud800"`, 1)
	fail(base, chainDigest(base), []byte(bad), chainDigest([]byte(bad)), al.Invalid)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if x, e := GenerateIntGridCandidates(ctx, s, base, chainDigest(base), req, chainDigest(req)); al.CodeOf(e) != al.Canceled || !reflect.DeepEqual(x, IntGridCandidateReport{}) {
		t.Fatal(x, e)
	}
}

func TestIntGridCandidatesNoHandlersSameStepAndCaps(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	add := func(name string, in al.Ports, out al.Kind, effect al.Effect) {
		caps := []string(nil)
		if effect != al.Pure {
			caps = []string{"test.cap"}
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: in, Output: out, Effect: effect, Capabilities: caps},
			Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }})
		if e != nil {
			t.Fatal(e)
		}
	}
	add("test.bin", al.Ports{"left": al.Int, "right": al.Int}, al.Int, al.Pure)
	add("test.pad", al.Ports{"text": al.String}, al.Int, al.Pure)
	add("test.effect", al.Ports{"x": al.Int}, al.Int, al.Write)
	s := r.Snapshot()
	f := al.New("grid", al.Ports{})
	f.Outputs["result"] = f.Add("both", "test.bin@1.0.0", al.Args{"left": al.Value(int64(0)), "right": al.Value(int64(1))})
	makeBase := func(f al.Formula) ([]byte, string) {
		t.Helper()
		b, e := json.Marshal(f)
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(s, f)
		if e != nil {
			t.Fatal(e)
		}
		return b, p.Hash()
	}
	base, plan := makeBase(f)
	req := IntGridCandidateRequest{Schema: 1, IncumbentPlan: plan, Contract: DraftContract{Description: "synthetic", Inputs: al.Ports{}, Outputs: al.Ports{"result": al.Int}, Allow: []string{"test.bin@1.0.0"}}, MaxCandidates: 4,
		Axes: [2]IntLiteralGridAxis{{Step: "both", Port: "right", Values: []int64{math.MaxInt64, 1}}, {Step: "both", Port: "left", Values: []int64{0, math.MinInt64}}}}
	run := func(base []byte, r IntGridCandidateRequest) (IntGridCandidateReport, error) {
		b, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		return GenerateIntGridCandidates(t.Context(), s, base, chainDigest(base), b, chainDigest(b))
	}
	got, e := run(base, req)
	if e != nil || calls != 0 || len(got.Candidates) != 4 || got.Axes[0].Port != "left" {
		t.Fatal(got, e, calls)
	}
	want := [][2]int64{{math.MinInt64, 1}, {math.MinInt64, math.MaxInt64}, {0, 1}, {0, math.MaxInt64}}
	for i, c := range got.Candidates {
		if c.Values != want[i] {
			t.Fatal(c)
		}
		x, e := al.Decode([]byte(c.FormulaJSON))
		if e != nil {
			t.Fatal(e)
		}
		a := x.(al.Inputs)["steps"].([]any)[0].(al.Inputs)["with"].(al.Inputs)
		if a["left"].(al.Inputs)["value"] != want[i][0] || a["right"].(al.Inputs)["value"] != want[i][1] {
			t.Fatal(a)
		}
		if (c.PlanSHA256 == plan) != (i == 2) {
			t.Fatal("baseline must occur exactly when explicitly requested", c)
		}
	}
	// Reordered axes/values do not change generated candidate IDs or bytes.
	reverse := req
	reverse.Axes = [2]IntLiteralGridAxis{req.Axes[1], req.Axes[0]}
	for i := range reverse.Axes {
		v := reverse.Axes[i].Values
		reverse.Axes[i].Values = []int64{v[1], v[0]}
	}
	if x, e := run(base, reverse); e != nil || !reflect.DeepEqual(x.Candidates, got.Candidates) {
		t.Fatal(x, e)
	}
	refuse := func(base []byte, r IntGridCandidateRequest, c al.Code) {
		t.Helper()
		x, e := run(base, r)
		if al.CodeOf(e) != c || !reflect.DeepEqual(x, IntGridCandidateReport{}) || calls != 0 {
			t.Fatal(c, x, e, calls)
		}
	}
	bad := req
	bad.Axes[1] = bad.Axes[0]
	refuse(base, bad, al.Invalid)
	bad = req
	bad.Axes[0].Values = []int64{1, 1}
	refuse(base, bad, al.Invalid)
	bad = req
	bad.Axes[0].Values = []int64{1, 2, 3, 4}
	bad.Axes[1].Values = []int64{5, 6, 7, 8}
	bad.MaxCandidates = 8
	refuse(base, bad, al.Limit)
	bad = req
	bad.IncumbentPlan = strings.Repeat("0", 64)
	refuse(base, bad, al.Conflict)
	bad = req
	bad.Contract.Allow = []string{"test.bin@1.0.0", "test.effect@1.0.0"}
	refuse(base, bad, al.Denied)
	bad = req
	bad.Axes[0].Port = "unknown"
	refuse(base, bad, al.Invalid)
	ref := al.New("grid", al.Ports{"x": al.Int})
	ref.Outputs["result"] = ref.Add("both", "test.bin@1.0.0", al.Args{"left": al.Ref("inputs.x"), "right": al.Value(int64(1))})
	raw, hash := makeBase(ref)
	bad = req
	bad.IncumbentPlan = hash
	bad.Contract.Inputs = ref.Inputs
	refuse(raw, bad, al.Invalid)
	large := al.New("grid", al.Ports{})
	both := large.Add("both", "test.bin@1.0.0", al.Args{"left": al.Value(int64(0)), "right": al.Value(int64(1))})
	pad := large.Add("pad", "test.pad@1.0.0", al.Args{"text": al.Value(strings.Repeat("x", 20000))})
	large.Outputs["result"] = large.Add("final", "test.bin@1.0.0", al.Args{"left": both, "right": pad})
	raw, hash = makeBase(large)
	bad = req
	bad.IncumbentPlan = hash
	bad.Contract.Allow = []string{"test.bin@1.0.0", "test.pad@1.0.0"}
	refuse(raw, bad, al.Limit)
	// Pin-valid escaped surrogate in an unrelated authored literal cannot
	// be normalized silently, even if the baseline native plan pin matches.
	badRaw := []byte(strings.Replace(string(raw), strings.Repeat("x", 20000), `\ud800`, 1))
	refuse(badRaw, bad, al.Invalid)
}
