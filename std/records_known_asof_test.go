package std_test

import (
	"encoding/json"
	"math"
	"math/big"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func knownAsOfInputs(left, right []any, age int64) al.Inputs {
	return al.Inputs{"left": left, "right": right, "left_key": "asset", "right_key": "metric",
		"left_decision": "at", "right_observed": "seen", "right_available": "released", "max_age": age}
}
func knownAsOfLeft(key any, at int64) al.Inputs { return al.Inputs{"asset": key, "at": at} }
func knownAsOfRight(key any, obs, avail int64, label string) al.Inputs {
	return al.Inputs{"metric": key, "seen": obs, "released": avail, "label": label}
}

func knownAsOfOracle(left, right []any, age int64) []any {
	out := make([]any, 0, len(left))
	for _, item := range left {
		l := item.(al.Inputs)
		at := l["at"].(int64)
		var best al.Inputs
		for _, item := range right {
			r := item.(al.Inputs)
			if l["asset"] != r["metric"] || r["seen"].(int64) > at || r["released"].(int64) > at {
				continue
			}
			delta := new(big.Int).Sub(big.NewInt(at), big.NewInt(r["seen"].(int64)))
			if delta.Cmp(big.NewInt(age)) > 0 {
				continue
			}
			if best == nil || r["seen"].(int64) > best["seen"].(int64) ||
				(r["seen"] == best["seen"] && r["released"].(int64) > best["released"].(int64)) {
				best = r
			}
		}
		pair := al.Inputs{"left": l, "right": nil}
		if best != nil {
			pair["right"] = best
		}
		out = append(out, pair)
	}
	return out
}

func TestRecordsJoinKnownAsOfOracle(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	const name = "records.join_known_asof_keyed@1.0.0"
	check := func(left, right []any, age int64) []any {
		t.Helper()
		in := knownAsOfInputs(left, right, age)
		before, _ := json.Marshal(in)
		got, err := c.Invoke(t.Context(), name, in, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, knownAsOfOracle(left, right, age)) {
			t.Fatal("release sweep disagreed with independent oracle", err)
		}
		after, _ := json.Marshal(in)
		if string(before) != string(after) {
			t.Fatal("input records were mutated")
		}
		return got.([]any)
	}
	left := []any{
		knownAsOfLeft("sensor", 40), knownAsOfLeft("sensor", 15), knownAsOfLeft("sensor", 10), knownAsOfLeft("sensor", 30),
		knownAsOfLeft("sensor", 9), knownAsOfLeft(int64(5), 15), knownAsOfLeft("5", 15),
		knownAsOfLeft("boundary", math.MaxInt64), knownAsOfLeft("boundary", -1),
		knownAsOfLeft("boundary", math.MinInt64), knownAsOfLeft("sensor", 15),
	}
	right := []any{
		knownAsOfRight("sensor", 25, 40, "future revision"),
		knownAsOfRight("sensor", 7, 30, "older backfill"),
		knownAsOfRight("sensor", 25, 30, "fresh observation"),
		knownAsOfRight("sensor", 10, 15, "published correction"),
		knownAsOfRight("sensor", 10, 10, "initial"),
		knownAsOfRight(int64(5), 0, 0, "numeric"),
		knownAsOfRight("5", 0, 0, "text"),
		knownAsOfRight("boundary", math.MinInt64, math.MinInt64, "min"),
	}
	got := check(left, right, math.MaxInt64)
	want := []string{"future revision", "published correction", "initial", "fresh observation", "", "numeric", "text", "", "min", "min", "published correction"}
	for j, pair := range got {
		m := pair.(al.Inputs)["right"]
		if want[j] == "" {
			if m != nil {
				t.Fatalf("unexpected match at %d", j)
			}
		} else if row, ok := m.(al.Inputs); !ok || row["label"] != want[j] {
			t.Fatalf("wrong explicit fixture row %d", j)
		}
	}
	check(left, right, 0)
	check([]any{}, []any{}, 0)
	rng := rand.New(rand.NewSource(71))
	keys := []any{"A", "5", int64(5), int64(0)}
	for trial := 0; trial < 180; trial++ {
		var ls, rs []any
		seen := map[[3]int64]bool{}
		for range 30 {
			k := rng.Intn(len(keys))
			ob := int64(rng.Intn(17) - 8)
			av := ob + int64(rng.Intn(15))
			sig := [3]int64{int64(k), ob, av}
			if !seen[sig] {
				rs = append(rs, knownAsOfRight(keys[k], ob, av, "random fixture"))
				seen[sig] = true
			}
			ls = append(ls, knownAsOfLeft(keys[rng.Intn(len(keys))], int64(rng.Intn(27)-12)))
		}
		rng.Shuffle(len(rs), func(a, b int) { rs[a], rs[b] = rs[b], rs[a] })
		check(ls, rs, int64(rng.Intn(22)))
	}
}

func TestRecordsJoinKnownAsOfReject(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	l := knownAsOfLeft("x", 20)
	r := knownAsOfRight("x", 1, 2, "never-echo")
	bigRow := knownAsOfRight("x", 1, 2, strings.Repeat("x", 274_000))
	overRows := make([]any, 4097)
	for j := range overRows {
		overRows[j] = l
	}
	for _, tc := range []struct {
		input al.Inputs
		code  al.Code
	}{
		{knownAsOfInputs([]any{}, []any{r, r}, 3), al.Conflict},
		{knownAsOfInputs([]any{l}, []any{knownAsOfRight("x", 3, 2, "never-echo")}, 3), al.Invalid},
		{knownAsOfInputs([]any{knownAsOfLeft(false, 20)}, []any{}, 3), al.Invalid},
		{knownAsOfInputs([]any{l}, []any{al.Inputs{"metric": "x", "seen": int64(1)}}, 20), al.Invalid},
		{knownAsOfInputs([]any{l}, []any{r}, -1), al.Invalid},
		{knownAsOfInputs(overRows, []any{}, 2), al.Limit},
		{knownAsOfInputs([]any{l, l, l, l}, []any{bigRow}, 20), al.Limit},
		{knownAsOfInputs([]any{}, []any{bigRow, bigRow, bigRow, bigRow}, 20), al.Limit},
	} {
		got, err := c.Invoke(t.Context(), "records.join_known_asof_keyed@1.0.0", tc.input, al.Limits{})
		if got != nil || !al.Is(err, tc.code) || strings.Contains(err.Error(), "never-echo") {
			t.Fatalf("expected redacted %s, got %v", tc.code, err)
		}
	}
}
