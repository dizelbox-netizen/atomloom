package lab

import (
	"context"
	"encoding/base64"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func chainCase(id, raw, want string) Scenario {
	return Scenario{Schema: 1, ID: id, Family: "family-" + id,
		Input:    al.Inputs{"value": base64.StdEncoding.EncodeToString([]byte(raw))},
		Expected: al.Inputs{"result": want}}
}

func TestTypedChainAndDisjointHoldout(t *testing.T) {
	s := std.Registry().Snapshot()
	g := ChainGoal{Input: al.String, Output: al.String, Allow: []string{"text.trim@1.0.0", "encoding.base64_decode@1.0.0", "encoding.base64_encode@1.0.0"}, MaxDepth: 3, MaxCandidates: 64}
	train := []Scenario{chainCase("train", "  alpha  ", "alpha")}
	valid := []Scenario{chainCase("validation", "\tbeta ", "beta")}
	d, err := SynthesizeChain(context.Background(), s, g, train, valid)
	if err != nil || d.CatalogHash == "" || d.PlanHash == "" || d.TrainingHash == d.ValidationHash ||
		!slices.Equal(d.Operations, []string{"encoding.base64_decode@1.0.0", "text.trim@1.0.0"}) {
		t.Fatal(d, err)
	}
	p, err := VerifyChain(context.Background(), s, g, d, []Scenario{chainCase("holdout", " gamma\t", "gamma")})
	if err != nil || p.Cases != 1 || p.Correct != 1 || p.Tools != 0 || p.Models != 0 {
		t.Fatal(p, err)
	}
	if _, err = VerifyChain(context.Background(), s, g, d, train); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	mut := d
	mut.Document.Outputs["result"] = al.Value("spoofed")
	if _, err = VerifyChain(context.Background(), s, g, mut, []Scenario{chainCase("new", " delta\t", "delta")}); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	g.MaxCandidates = 1
	if _, err = SynthesizeChain(context.Background(), s, g, train, valid); !al.Is(err, al.Limit) {
		t.Fatal(err)
	}
}

func TestSynthesisNeverAcceptsReadAtoms(t *testing.T) {
	r := std.Registry()
	name := "test.read"
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"x": al.String}, Output: al.String, Effect: al.Read, Capabilities: []string{"net.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("live handler reached"); return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	g := ChainGoal{Input: al.String, Output: al.String, Allow: []string{name + "@1.0.0"}, MaxDepth: 2, MaxCandidates: 8}
	if _, err := SynthesizeChain(context.Background(), r.Snapshot(), g, []Scenario{chainCase("train", " a ", "a")}, []Scenario{chainCase("valid", " b ", "b")}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}
