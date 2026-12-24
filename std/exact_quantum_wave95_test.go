package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"os"
	"testing"
)

func TestQuantumWave95Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/quantum-wave95/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want, doc := load("input.json"), load("expected.json"), load("formula.json")
	reg := new(al.Registry)
	if e := registerQuantumWave95(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
		if id == "observed_syndrome" {
			steps[id] = steps["syndrome"].(al.Inputs)["syndrome"]
			continue
		}
		for k, r := range s["with"].(al.Inputs) {
			ref := r.(al.Inputs)["ref"].(string)
			if len(ref) >= 7 && ref[:7] == "inputs." {
				x[k] = in[ref[7:]]
			} else {
				x[k] = steps[ref[6:]]
			}
		}
		got, e := c.Invoke(t.Context(), s["use"].(string), x, al.Limits{})
		if e != nil {
			t.Fatal(id, e)
		}
		a, e := json.Marshal(got)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[id])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got %s want %s", id, a, b)
		}
		steps[id] = got
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e = c.Invoke(ctx, s["use"].(string), x, al.Limits{}); !al.Is(e, al.Canceled) {
			t.Fatal(id, "cancel", e)
		}
	}
}
func TestQuantumWave95Boundaries(t *testing.T) {
	ctx := t.Context()
	gen := func(p string, s int64) al.Inputs { return al.Inputs{"pauli": p, "sign": s} }
	// −I can arise from the product of individually positive commuting generators.
	x, e := q95Stabilizer(ctx, al.Inputs{"qubits": int64(2), "generators": []any{gen("XX", 1), gen("ZZ", 1), gen("YY", 1)}})
	if e != nil || x.(al.Inputs)["consistent"] != false || x.(al.Inputs)["rank"] != int64(2) || x.(al.Inputs)["logical_qubits"] != nil {
		t.Fatal(x, e)
	}
	x, e = q95Decode(ctx, al.Inputs{"qubits": int64(1), "generators": []any{gen("Z", 1), gen("Z", 1)}, "syndrome": []any{int64(0), int64(1)}})
	if e != nil || x.(al.Inputs)["feasible"] != false {
		t.Fatal(x, e)
	}
	// Norm uses widened squares; ⟨Y⟩ for (MinInt64, i*MaxInt64).
	a, b := big.NewInt(math.MinInt64), big.NewInt(math.MaxInt64)
	norm := new(big.Int).Add(new(big.Int).Mul(a, a), new(big.Int).Mul(b, b))
	state := al.Inputs{"qubits": int64(1), "norm_squared": norm.String(), "amplitudes": []any{al.Inputs{"real": int64(math.MinInt64), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(math.MaxInt64)}}}
	v, e := q95Expectation(ctx, al.Inputs{"state": state, "pauli": "Y"})
	expected := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(2), new(big.Int).Mul(a, b)), norm).RatString()
	if e != nil || v.(al.Inputs)["expectation"] != expected {
		t.Fatal(v, e, expected)
	}
	if _, e = q95Read(al.Inputs{"qubits": int64(1), "norm_squared": "1", "amplitudes": state["amplitudes"]}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = q95CSS(ctx, al.Inputs{"qubits": int64(3), "x_checks": []any{int64(1)}, "z_checks": []any{int64(3)}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = q95Gates(make([]any, 33), 8); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	gates := []any{}
	for i := 0; i < 32; i++ {
		gates = append(gates, al.Inputs{"op": "H", "targets": []any{int64(i % 8)}})
	}
	v, e = q95Circuit(ctx, al.Inputs{"qubits": int64(8), "basis": int64(0), "gates": gates})
	if e != nil || v.(al.Inputs)["norm_squared"] != "4294967296" {
		t.Fatal(e)
	}
	if _, e = q95Density(ctx, al.Inputs{"state": v, "subset": []any{int64(0), int64(1), int64(2), int64(3), int64(4)}}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
