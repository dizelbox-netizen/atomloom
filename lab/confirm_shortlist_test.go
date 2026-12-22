package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestConfirmDraftShortlistPreflightAndCounts(t *testing.T) {
	var registry al.Registry
	var calls [4]int
	for i, name := range []string{"inc", "good", "tie", "failure"} {
		e := registry.Register(al.Func{Descriptor: al.Spec{Name: "spy." + name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int},
			Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls[i]++
			if i == 3 && in["n"] == int64(5) {
				return nil, al.Reject(al.Invalid)
			}
			if i == 0 || i == 2 {
				return int64(-1), nil
			}
			return in["n"], nil
		}})
		if e != nil {
			t.Fatal(e)
		}
	}
	atoms := registry.Snapshot()
	document := func(name string) ShortlistDocument {
		raw := []byte(fmt.Sprintf("loom 1; formula %s; input n:int64; let step=spy.%s@1.0.0(n=$inputs.n); output y=$steps.step;", name, name))
		p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return ShortlistDocument{raw, chainDigest(raw), p.Hash()}
	}
	contract := []byte(`{"description":"synthetic","inputs":{"n":"int64"},"outputs":{"y":"int64"},"allow":["spy.inc@1.0.0","spy.good@1.0.0","spy.tie@1.0.0","spy.failure@1.0.0"]}`)
	units := func(mut func([]al.Inputs)) []byte {
		rows := make([]al.Inputs, 6)
		for i := range rows {
			rows[i] = al.Inputs{"case_id": fmt.Sprint(i), "input": al.Inputs{"n": int64(i)}, "expected": al.Inputs{"y": int64(i)}}
		}
		if mut != nil {
			mut(rows)
		}
		raw, e := json.Marshal(rows)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	original := units(nil)
	incumbent, good, tie := document("inc"), document("good"), document("tie")
	run := func(ctx context.Context, cases []byte, roster ...ShortlistDocument) (ShortlistReport, error) {
		return ConfirmDraftShortlist(ctx, atoms, contract, chainDigest(contract), cases, chainDigest(cases), incumbent, roster)
	}
	bad := good
	bad.SourceSHA256 = strings.Repeat("0", 64)
	other := tie
	other.PlanSHA256 = strings.Repeat("1", 64)
	for _, tc := range []struct {
		rows   []byte
		roster []ShortlistDocument
		want   al.Code
	}{
		{original, []ShortlistDocument{good, bad}, al.Conflict},
		{original, []ShortlistDocument{good, other}, al.Conflict},
		{original, []ShortlistDocument{good, good}, al.Conflict},
		{units(func(r []al.Inputs) { r[5]["input"] = r[0]["input"] }), []ShortlistDocument{good}, al.Conflict},
		{units(func(r []al.Inputs) { r[5]["expected"] = al.Inputs{"y": "wrong-kind"} }), []ShortlistDocument{good}, al.Invalid},
	} {
		got, e := run(t.Context(), tc.rows, tc.roster...)
		if !al.Is(e, tc.want) || !reflect.DeepEqual(got, ShortlistReport{}) || calls != ([4]int{}) {
			t.Fatal(got, e, calls)
		}
	}
	receipt, e := run(t.Context(), original, good, tie)
	if e != nil || calls != ([4]int{6, 6, 6, 0}) || receipt.Units != 6 || receipt.FamilySize != 2 ||
		receipt.CasesSHA256 != chainDigest(original) || receipt.ContractSHA256 != chainDigest(contract) ||
		receipt.IncumbentSourceSHA256 != incumbent.SourceSHA256 {
		t.Fatal(receipt, e, calls)
	}
	a, b := receipt.Candidates[0], receipt.Candidates[1]
	if a.Wins != 6 || a.Losses != 0 || a.Ties != 0 || a.TailNumerator != 1 || a.TailDenominator != 64 ||
		a.AdjustedNumerator != 2 || a.AdjustedDenominator != 64 || !a.PassesAlpha || a.Evidence != "passes_fixed_alpha" ||
		b.Ties != 6 || b.Evidence != "no_discordance" || b.PassesAlpha || b.TailNumerator != 1 || b.TailDenominator != 1 {
		t.Fatal(a, b)
	}
	got, e := run(t.Context(), original, good, document("failure"))
	if !al.Is(e, al.Invalid) || !reflect.DeepEqual(got, ShortlistReport{}) || calls != ([4]int{12, 12, 6, 6}) {
		t.Fatal(got, e, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, e = run(ctx, original, good)
	if !al.Is(e, al.Canceled) || !reflect.DeepEqual(got, ShortlistReport{}) {
		t.Fatal(got, e)
	}
}

func TestShortlistTailExact(t *testing.T) {
	// Exhaustively count small coin vectors independently of the recurrence.
	for n := 0; n <= 12; n++ {
		for wins := 0; wins <= n; wins++ {
			var count uint64
			for bits := 0; bits < 1<<n; bits++ {
				k := 0
				for x := bits; x > 0; x >>= 1 {
					k += x & 1
				}
				if k >= wins {
					count++
				}
			}
			a, b := shortlistTail(wins, n-wins)
			if a != count || b != uint64(1)<<n {
				t.Fatal(wins, n, a, b, count)
			}
		}
	}
	a, b := shortlistTail(32, 0)
	if a != 1 || b != 4294967296 {
		t.Fatal(a, b)
	}
	a, b = shortlistTail(0, 32)
	if a != 4294967296 || b != 4294967296 {
		t.Fatal(a, b)
	}
}
