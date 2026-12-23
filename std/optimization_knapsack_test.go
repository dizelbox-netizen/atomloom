package std

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func knapsackTestRow(id string, cost, value int64) al.Inputs {
	return al.Inputs{"id": id, "cost": cost, "value": value}
}
func knapsackTestInput(rows []any, capacity int64) al.Inputs {
	return al.Inputs{"rows": rows, "capacity": capacity}
}

// Independent exhaustive subset oracle with wide mathematical sums. No
// dynamic programming, recurrence, or reconstruction code is reused.
func knapsackBrute(rows []any, capacity int64) al.Inputs {
	bestValue := new(big.Int)
	var bestCost int64
	var bestMask uint64
	for mask := uint64(0); mask < uint64(1)<<uint(len(rows)); mask++ {
		value := new(big.Int)
		var cost int64
		valid := true
		for i, raw := range rows {
			if mask&(uint64(1)<<uint(i)) == 0 {
				continue
			}
			r := raw.(al.Inputs)
			c := r["cost"].(int64)
			if c > capacity-cost {
				valid = false
				break
			}
			cost += c
			value.Add(value, big.NewInt(r["value"].(int64)))
		}
		cmp := value.Cmp(bestValue)
		if valid && (cmp > 0 || cmp == 0 && (cost < bestCost || cost == bestCost && mask < bestMask)) {
			bestValue.Set(value)
			bestCost = cost
			bestMask = mask
		}
	}
	selected := make([]any, 0, len(rows))
	for i, raw := range rows {
		if bestMask&(uint64(1)<<uint(i)) == 0 {
			continue
		}
		r := raw.(al.Inputs)
		selected = append(selected, al.Inputs{"id": r["id"], "cost": r["cost"], "value": r["value"], "ordinal": int64(i)})
	}
	return al.Inputs{"capacity": capacity, "total_cost": bestCost, "remaining_capacity": capacity - bestCost, "total_value": bestValue.String(), "selected": selected}
}

func TestKnapsack01Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name      string
		rows      []any
		capacity  int64
		wantValue string
		ordinals  []int64
	}{
		{"empty", []any{}, 0, "0", nil},
		{"lab budget", []any{knapsackTestRow("A", 6, 12), knapsackTestRow("B", 5, 9), knapsackTestRow("C", 5, 9), knapsackTestRow("D", 4, 5), knapsackTestRow("E", 0, 1)}, 10, "19", []int64{1, 2, 4}},
		{"smallest spent", []any{knapsackTestRow("A", 3, 5), knapsackTestRow("B", 2, 5)}, 3, "5", []int64{1}},
		{"colex tie", []any{knapsackTestRow("A", 1, 2), knapsackTestRow("B", 1, 2), knapsackTestRow("C", 2, 4)}, 2, "4", []int64{0, 1}},
		{"free items once and zero tie omitted", []any{knapsackTestRow("A", 0, 0), knapsackTestRow("B", 0, 2), knapsackTestRow("C", 0, 3), knapsackTestRow("D", 1, 40)}, 0, "5", []int64{1, 2}},
		{"signed max and oversize cost", []any{knapsackTestRow("A", math.MaxInt64, math.MaxInt64), knapsackTestRow("B", 0, math.MaxInt64), knapsackTestRow("C", 1, math.MaxInt64)}, 1, "18446744073709551614", []int64{1, 2}},
		{"exact unnormalized ID", []any{knapsackTestRow("é", 1, 3), knapsackTestRow("e\u0301", 1, 3)}, 2, "6", []int64{0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(t.Context(), "optimization.knapsack_01_int@1.0.0", knapsackTestInput(tc.rows, tc.capacity), al.Limits{})
			if err != nil || !reflect.DeepEqual(got, knapsackBrute(tc.rows, tc.capacity)) {
				t.Fatalf("oracle mismatch %v %v", got, err)
			}
			out := got.(al.Inputs)
			if out["total_value"] != tc.wantValue {
				t.Fatal("unexpected exact objective")
			}
			var ordinals []int64
			for _, raw := range out["selected"].([]any) {
				ordinals = append(ordinals, raw.(al.Inputs)["ordinal"].(int64))
			}
			if !reflect.DeepEqual(ordinals, tc.ordinals) {
				t.Fatal("unexpected deterministic ordinals", ordinals)
			}
		})
	}
}

func TestKnapsack01Exhaustive(t *testing.T) {
	// All row cost/value combinations from {0,1,2}, n=0..4, capacity=0..5.
	total := 0
	var visit func([]any)
	visit = func(rows []any) {
		for capacity := int64(0); capacity <= 5; capacity++ {
			got, err := knapsack01(t.Context(), knapsackTestInput(rows, capacity))
			if err != nil || !reflect.DeepEqual(got, knapsackBrute(rows, capacity)) {
				t.Fatalf("rows=%v capacity=%d got=%v err=%v", rows, capacity, got, err)
			}
			total++
		}
		if len(rows) == 4 {
			return
		}
		for c := int64(0); c <= 2; c++ {
			for v := int64(0); v <= 2; v++ {
				next := append(append([]any{}, rows...), knapsackTestRow(fmt.Sprintf("row%d", len(rows)), c, v))
				visit(next)
			}
		}
	}
	visit([]any{})
	rng := rand.New(rand.NewSource(20261223))
	for n := 1; n <= 12; n++ {
		for sample := 0; sample < 8; sample++ {
			rows := make([]any, n)
			for i := range rows {
				cost, value := int64(rng.Intn(9)), int64(rng.Intn(13))
				if i%3 == 0 && sample%2 == 0 {
					value = math.MaxInt64
				}
				rows[i] = knapsackTestRow(fmt.Sprintf("row%d", i), cost, value)
			}
			capacity := int64(rng.Intn(20))
			got, err := knapsack01(t.Context(), knapsackTestInput(rows, capacity))
			if err != nil || !reflect.DeepEqual(got, knapsackBrute(rows, capacity)) {
				t.Fatalf("n=%d capacity=%d got=%v err=%v", n, capacity, got, err)
			}
			total++
		}
	}
	t.Logf("%d subset-oracle comparisons with value/cost/colex ties", total)
}

type knapsackCancelAfter struct {
	context.Context
	remaining int
	cancel    func()
}

func (c *knapsackCancelAfter) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestKnapsack01LimitsAndCancel(t *testing.T) {
	refuse := func(name string, in al.Inputs, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got, err := knapsack01(t.Context(), in)
			if got != nil || !al.Is(err, code) {
				t.Fatalf("want %s no result, got %v %v", code, got, err)
			}
		})
	}
	good := []any{knapsackTestRow("ok", 0, 1)}
	for _, tc := range []struct {
		name     string
		rows     []any
		capacity int64
		code     al.Code
	}{
		{"negative budget", good, -1, al.Invalid},
		{"budget cap", good, 8193, al.Limit},
		{"row cap", make([]any, 129), 0, al.Limit},
		{"non-object", []any{true}, 0, al.Invalid},
		{"missing", []any{al.Inputs{"id": "x", "cost": int64(0)}}, 0, al.Invalid},
		{"extra", []any{al.Inputs{"id": "x", "cost": int64(0), "value": int64(1), "extra": nil}}, 0, al.Invalid},
		{"boolean value", []any{al.Inputs{"id": "x", "cost": int64(0), "value": true}}, 0, al.Invalid},
		{"boolean cost", []any{al.Inputs{"id": "x", "cost": false, "value": int64(1)}}, 0, al.Invalid},
		{"negative cost", []any{knapsackTestRow("x", -1, 1)}, 0, al.Invalid},
		{"negative value", []any{knapsackTestRow("x", 0, -1)}, 0, al.Invalid},
		{"empty ID", []any{knapsackTestRow("", 0, 1)}, 0, al.Invalid},
		{"control ID", []any{knapsackTestRow("bad\u0085", 0, 1)}, 0, al.Invalid},
		{"invalid UTF8 ID", []any{knapsackTestRow("\xff", 0, 1)}, 0, al.Invalid},
		{"ID byte cap", []any{knapsackTestRow(strings.Repeat("é", 65), 0, 1)}, 0, al.Limit},
		{"duplicate ID", []any{knapsackTestRow("x", 0, 1), knapsackTestRow("x", 1, 2)}, 1, al.Invalid},
	} {
		refuse(tc.name, knapsackTestInput(tc.rows, tc.capacity), tc.code)
	}
	for _, cost := range []int64{0, 64} {
		rows := make([]any, knapsackMaxRows)
		for i := range rows {
			rows[i] = knapsackTestRow(fmt.Sprintf("item%03d", i), cost, math.MaxInt64)
		}
		got, err := knapsack01(t.Context(), knapsackTestInput(rows, knapsackMaxCapacity))
		if err != nil {
			t.Fatal("exact input cap rejected", err)
		}
		o := got.(al.Inputs)
		if o["total_value"] != "1180591620717411303296" || o["total_cost"] != cost*128 || len(o["selected"].([]any)) != 128 {
			t.Fatal("wide objective or cap mismatch", o)
		}
		raw, err := json.Marshal(got)
		if err != nil || len(raw) > knapsackMaxOutput {
			t.Fatal("unexpected wire limit")
		}
	}
	// Escaped JSON bytes matter: every ID is exactly 128 UTF-8 bytes,
	// but the amp-less '<' characters expand to six-byte JSON escapes.
	rows := make([]any, knapsackMaxRows)
	for i := range rows {
		rows[i] = knapsackTestRow(strings.Repeat("<", 125)+fmt.Sprintf("%03d", i), 0, 1)
	}
	refuse("actual escaped output cap", knapsackTestInput(rows, 0), al.Limit)
	// Exact ID byte cap is accepted without semantic normalization.
	if got, err := knapsack01(t.Context(), knapsackTestInput([]any{knapsackTestRow(strings.Repeat("é", 64), 0, 1)}, 0)); err != nil || got == nil {
		t.Fatal("exact ID bytes rejected", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := knapsack01(ctx, knapsackTestInput(good, 0)); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("pre-cancel", err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	mid := &knapsackCancelAfter{Context: ctx, remaining: 300, cancel: cancel}
	if got, err := knapsack01(mid, knapsackTestInput(rows, knapsackMaxCapacity)); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("mid-DP cancel", err)
	}
}
