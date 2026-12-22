package lab

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestAvailabilityIntentBilingualClosedClausesAndExactPlans(t *testing.T) {
	ctx := context.Background()
	stock := std.Registry().Snapshot()
	c := al.Compiler{Atoms: stock}
	var calls atomic.Int64
	var r al.Registry
	for _, key := range []string{"time.interval_subtract@1.0.0", "time.interval_intersection@1.0.0", "records.count@1.0.0"} {
		spec, ok := stock.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return c.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	s := r.Snapshot()
	for _, tc := range []struct {
		english, russian string
		relation         AvailabilityRelation
		count            bool
		use, pin         string
		operands         map[string]string
	}{
		{
			"Show usable windows.", "ПОКАЖИ ДОСТУПНЫЕ ИНТЕРВАЛЫ",
			AvailabilityUsable, false, "time.interval_subtract@1.0.0", "b8247e5c4e20b8a64741b5f4cc1d6ad191bb676df3e9ab749e79c44b2c17fd96",
			map[string]string{"base": "available", "remove": "blocked"},
		},
		{
			"  Show usable windows and count them  ", "Покажи доступные интервалы и посчитай их.",
			AvailabilityUsable, true, "time.interval_subtract@1.0.0", "20b8132d7c1e032b4be7aa927a9f16f466875956e4e13f5c1e421098433abcc2",
			map[string]string{"base": "available", "remove": "blocked"},
		},
		{
			"Show conflicting windows", "Покажи конфликтующие интервалы.",
			AvailabilityOverlap, false, "time.interval_intersection@1.0.0", "53d6578179a6a07896368408b512e04504eec28b2064e3c6e9d9280ac81c1b70",
			map[string]string{"left": "available", "right": "blocked"},
		},
		{
			"Show conflicting windows and count them.", "Покажи конфликтующие интервалы и посчитай их",
			AvailabilityOverlap, true, "time.interval_intersection@1.0.0", "5a72317b6c94c8e5db5c5c8c62c51d9dab4a1cfdda4443461995739b05296d4d",
			map[string]string{"left": "available", "right": "blocked"},
		},
	} {
		t.Run(tc.english, func(t *testing.T) {
			intent := AvailabilityIntent{Schema: 1, Relation: tc.relation, Count: tc.count}
			fromFrame, err := ReviewAvailabilityIntent(ctx, s, intent)
			if err != nil {
				t.Fatal(err)
			}
			for _, phrase := range []string{tc.english, tc.russian} {
				got, err := ReviewAvailabilityRequest(ctx, s, phrase)
				if err != nil || !reflect.DeepEqual(got, fromFrame) {
					t.Fatalf("translation must agree with typed frame: %+v (%v)", got, err)
				}
			}
			got := fromFrame
			if got.Status != "review_candidate" || got.PlanSHA256 != tc.pin || *got.Intent != intent ||
				got.Semantics.Rule != string(tc.relation) || !reflect.DeepEqual(got.Semantics.Operands, tc.operands) ||
				got.Semantics.Boundary != "start_inclusive_end_exclusive" || got.Semantics.Units != "same_coordinate_units" ||
				(got.Semantics.CountMeaning != "") != tc.count {
				t.Fatalf("wrong static review metadata: %+v", got)
			}
			f, err := al.Parse([]byte(got.Canonical))
			if err != nil || len(f.Steps) < 1 || f.Steps[0].Use != tc.use || f.Steps[0].Control != nil {
				t.Fatalf("wrong canonical set operation: %+v (%v)", f, err)
			}
			roles, _ := json.Marshal(f.Steps[0].With)
			expected := map[string]map[string]string{}
			for role, from := range tc.operands {
				expected[role] = map[string]string{"ref": "inputs." + from}
			}
			wantRoles, _ := json.Marshal(expected)
			if string(roles) != string(wantRoles) {
				t.Fatalf("wrong operand orientation: %s", roles)
			}
			outputs, steps := len(f.Outputs), len(f.Steps)
			if tc.count {
				if outputs != 2 || steps != 2 || f.Steps[1].Use != "records.count@1.0.0" || f.Steps[1].Control != nil {
					t.Fatalf("missing compositional count step: %+v", f)
				}
			} else if outputs != 1 || steps != 1 {
				t.Fatalf("uncounted phrase added steps/outputs: %+v", f)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("compile-only review invoked %d native handlers", calls.Load())
	}
}

func TestAvailabilityIntentSeparateExactHalfOpenReplay(t *testing.T) {
	s := std.Registry().Snapshot()
	ctx := context.Background()
	const n = int64(9007199254740993)
	rows := func(intervals ...[2]int64) []any {
		out := make([]any, 0, len(intervals))
		for _, p := range intervals {
			out = append(out, al.Inputs{"start": p[0], "end": p[1]})
		}
		return out
	}
	input := al.Inputs{
		"available": rows([2]int64{n, n + 8}, [2]int64{n + 10, n + 12}),
		"blocked":   rows([2]int64{n + 2, n + 4}, [2]int64{n + 8, n + 10}),
	}
	for _, tc := range []struct {
		text string
		want al.Inputs
	}{
		{"Покажи доступные интервалы и посчитай их.", al.Inputs{
			"windows": rows([2]int64{n, n + 2}, [2]int64{n + 4, n + 8}, [2]int64{n + 10, n + 12}), "count": int64(3),
		}},
		{"Show conflicting windows and count them.", al.Inputs{
			"windows": rows([2]int64{n + 2, n + 4}), "count": int64(1),
		}},
		{"Show usable windows.", al.Inputs{"windows": rows([2]int64{n, n + 2}, [2]int64{n + 4, n + 8}, [2]int64{n + 10, n + 12})}},
	} {
		got, err := ReviewAvailabilityRequest(ctx, s, tc.text)
		if err != nil {
			t.Fatal(err)
		}
		// Replay is an explicit separate call on a hand-authored synthetic
		// oracle. Review itself cannot accept inputs or invoke the plan.
		p, err := (al.Compiler{Atoms: s}).CompileJSON([]byte(got.Canonical))
		if err != nil || p.Hash() != got.PlanSHA256 {
			t.Fatalf("detached plan hash mismatch: %v", err)
		}
		actual, err := p.Run(ctx, input)
		if err != nil || !reflect.DeepEqual(actual, tc.want) {
			t.Fatalf("exact half-open outputs differ: got %#v want %#v (%v)", actual, tc.want, err)
		}
	}
}

func TestAvailabilityIntentAbstainsWithoutEchoOrCatalogUse(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{
		"", "Show the windows", "Show open windows and count them.",
		"Show usable windows and book them.", "Show conflicting windows and notify me.",
		"Show usable windows; time.interval_subtract@1.0.0",
		"Show usable windows and Show conflicting windows.", "Show conflicting windows.\nShow usable windows.",
		"Show usable windows\n", "Покажи доступные интервалы and count them.",
		"Show conflicting windows и посчитай их.", "Покажи интервалы", "Покажи доступные интервалы и запланируй их.",
		"Montre les créneaux disponibles.", "Show usable windows..", "Show usable windows and count them? /tmp/file",
	} {
		got, err := ReviewAvailabilityRequest(ctx, al.Snapshot{}, raw)
		wire, encErr := json.Marshal(got)
		if err != nil || encErr != nil || string(wire) != `{"status":"needs_clarification"}` {
			t.Fatalf("unsupported request must not echo, compile, or issue a formula: %q (%s, %v, %v)", raw, wire, err, encErr)
		}
	}
	for _, tc := range []struct {
		raw  string
		code al.Code
	}{
		{strings.Repeat("я", MaxAvailabilityRequestBytes/2+1), al.Limit},
		{string([]byte{0xff}), al.Invalid},
	} {
		if r, err := ReviewAvailabilityRequest(ctx, al.Snapshot{}, tc.raw); !al.Is(err, tc.code) || r != (AvailabilityIntentReview{}) {
			t.Fatalf("malformed input must have zero result: %+v (%v)", r, err)
		}
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := ReviewAvailabilityRequest(canceled, al.Snapshot{}, "Show usable windows."); !al.Is(err, al.Canceled) {
		t.Fatalf("canceled request not rejected: %v", err)
	}
}

func TestAvailabilityIntentOnlyUsesExactPureTypedTargets(t *testing.T) {
	ctx := context.Background()
	stock := std.Registry().Snapshot()
	subtract, _ := stock.Lookup("time.interval_subtract@1.0.0")
	for _, tc := range []struct {
		change func(*al.Spec)
		code   al.Code
	}{
		{func(s *al.Spec) { s.Version = "2.0.0" }, al.Version},
		{func(s *al.Spec) { s.Effect, s.Capabilities = al.Read, []string{"fixture.read"} }, al.Denied},
		{func(s *al.Spec) { s.Inputs = al.Ports{"left": al.Records, "right": al.Records} }, al.Conflict},
		{func(s *al.Spec) { s.Output = al.Int }, al.Conflict},
	} {
		var r al.Registry
		spec := subtract
		tc.change(&spec)
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
			t.Fatal("catalog validation invoked an atom")
			return nil, nil
		}}); err != nil {
			t.Fatal(err)
		}
		got, err := ReviewAvailabilityRequest(ctx, r.Snapshot(), "Show usable windows.")
		if !al.Is(err, tc.code) || got != (AvailabilityIntentReview{}) {
			t.Fatalf("unexpected catalog verdict: %+v (%v)", got, err)
		}
	}
	var r al.Registry
	if err := r.Register(al.Func{Descriptor: subtract, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("uncounted review executed an atom")
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	if got, err := ReviewAvailabilityRequest(ctx, r.Snapshot(), "Show usable windows."); err != nil || got.Status != "review_candidate" {
		t.Fatalf("unused comparator/count must not be required: %+v (%v)", got, err)
	}
	if _, err := ReviewAvailabilityRequest(ctx, r.Snapshot(), "Show usable windows and count them."); !al.Is(err, al.Version) {
		t.Fatalf("requested count must have exact catalog entry: %v", err)
	}
	for _, intent := range []AvailabilityIntent{
		{Schema: 2, Relation: AvailabilityUsable}, {Schema: 1, Relation: "book_windows"},
	} {
		if _, err := ReviewAvailabilityIntent(ctx, stock, intent); !al.Is(err, al.Invalid) {
			t.Fatalf("invalid typed intent accepted: %+v (%v)", intent, err)
		}
	}
}
