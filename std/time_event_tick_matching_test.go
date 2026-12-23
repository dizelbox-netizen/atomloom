package std

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func eventTickInputs(e, o []int64, early, late int64) al.Inputs {
	array := func(s []int64) []any {
		a := make([]any, len(s))
		for i, x := range s {
			a[i] = x
		}
		return a
	}
	return al.Inputs{"expected": array(e), "observed": array(o), "early": early, "late": late}
}

func eventTickPair(i int64, e int64, j int64, o int64, lag int64) al.Inputs {
	return al.Inputs{"expected_index": i, "expected_tick": e, "observed_index": j, "observed_tick": o, "lag": lag}
}

func eventTickUnmatched(i, tick int64) al.Inputs {
	return al.Inputs{"index": i, "tick": tick}
}

func eventTickResult(pairs, missing, extra []any) al.Inputs {
	return al.Inputs{"pairs": pairs, "unmatched_expected": missing, "unmatched_observed": extra}
}

func TestEventTickMatchingExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(e, o []int64, early, late int64) (any, error) {
		return c.Invoke(t.Context(), "time.match_event_ticks_int@1.0.0", eventTickInputs(e, o, early, late), al.Limits{})
	}
	cases := []struct {
		name        string
		e, o        []int64
		early, late int64
		want        al.Inputs
	}{
		{"duplicates and gaps", []int64{100, 110, 120, 130, 130, 140}, []int64{95, 102, 111, 130, 130, 145, 160}, 2, 5,
			eventTickResult([]any{
				eventTickPair(0, 100, 1, 102, 2), eventTickPair(1, 110, 2, 111, 1), eventTickPair(3, 130, 3, 130, 0),
				eventTickPair(4, 130, 4, 130, 0), eventTickPair(5, 140, 5, 145, 5),
			}, []any{eventTickUnmatched(2, 120)}, []any{eventTickUnmatched(0, 95), eventTickUnmatched(6, 160)})},
		{"earliest feasible not nearest", []int64{0, 10}, []int64{9}, 2, 10,
			eventTickResult([]any{eventTickPair(0, 0, 0, 9, 9)}, []any{eventTickUnmatched(1, 10)}, []any{})},
		{"inclusive early late", []int64{10, 20}, []int64{8, 25}, 2, 5,
			eventTickResult([]any{eventTickPair(0, 10, 0, 8, -2), eventTickPair(1, 20, 1, 25, 5)}, []any{}, []any{})},
		{"positive MaxInt64 lag", []int64{math.MinInt64}, []int64{-1}, 0, math.MaxInt64,
			eventTickResult([]any{eventTickPair(0, math.MinInt64, 0, -1, math.MaxInt64)}, []any{}, []any{})},
		{"negative MaxInt64 lag", []int64{math.MaxInt64}, []int64{0}, math.MaxInt64, 0,
			eventTickResult([]any{eventTickPair(0, math.MaxInt64, 0, 0, -math.MaxInt64)}, []any{}, []any{})},
		{"full range positive mismatch", []int64{math.MinInt64}, []int64{math.MaxInt64}, math.MaxInt64, math.MaxInt64,
			eventTickResult([]any{}, []any{eventTickUnmatched(0, math.MinInt64)}, []any{eventTickUnmatched(0, math.MaxInt64)})},
		{"full range negative mismatch", []int64{math.MaxInt64}, []int64{math.MinInt64}, math.MaxInt64, math.MaxInt64,
			eventTickResult([]any{}, []any{eventTickUnmatched(0, math.MaxInt64)}, []any{eventTickUnmatched(0, math.MinInt64)})},
		{"negative lag outside signed tolerance", []int64{0}, []int64{math.MinInt64}, math.MaxInt64, math.MaxInt64,
			eventTickResult([]any{}, []any{eventTickUnmatched(0, 0)}, []any{eventTickUnmatched(0, math.MinInt64)})},
		{"empty expected", nil, []int64{0, 0}, 0, 0, eventTickResult([]any{}, []any{}, []any{eventTickUnmatched(0, 0), eventTickUnmatched(1, 0)})},
		{"empty observed", []int64{-1, 1}, nil, 0, 0, eventTickResult([]any{}, []any{eventTickUnmatched(0, -1), eventTickUnmatched(1, 1)}, []any{})},
		{"both empty", nil, nil, 0, 0, eventTickResult([]any{}, []any{}, []any{})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := call(tc.e, tc.o, tc.early, tc.late)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v %v want %v", got, err, tc.want)
			}
		})
	}
}

// An independent exhaustive small bipartite matching oracle: allow any
// unused observed ordinal, including crossing assignments. This is not the
// chronological greedy implementation.
func bruteEventMatch(e, o []int64, early, late int64) int {
	var visit func(int, uint64) int
	visit = func(i int, used uint64) int {
		if i == len(e) {
			return 0
		}
		best := visit(i+1, used)
		for j, tick := range o {
			diff := tick - e[i] // small test alphabet only
			if used&(uint64(1)<<j) == 0 && diff >= -early && diff <= late {
				best = max(best, 1+visit(i+1, used|uint64(1)<<j))
			}
		}
		return best
	}
	return visit(0, 0)
}

func TestEventTickMatchingExhaustive(t *testing.T) {
	// All nondecreasing sequences over {-1,0,1}, lengths zero through four.
	sequences := [][]int64{nil}
	var walk func([]int64, int64)
	walk = func(prefix []int64, low int64) {
		if len(prefix) == 4 {
			return
		}
		for tick := low; tick <= 1; tick++ {
			next := append(append([]int64{}, prefix...), tick)
			sequences = append(sequences, next)
			walk(next, tick)
		}
	}
	walk(nil, -1)
	for _, e := range sequences {
		for _, o := range sequences {
			for early := int64(0); early <= 3; early++ {
				for late := int64(0); late <= 3; late++ {
					out, err := matchEventTicks(t.Context(), eventTickInputs(e, o, early, late))
					if err != nil {
						t.Fatal(e, o, early, late, err)
					}
					r := out.(al.Inputs)
					pairs := r["pairs"].([]any)
					if len(pairs) != bruteEventMatch(e, o, early, late) {
						t.Fatalf("not maximum: %v %v %d %d %v", e, o, early, late, r)
					}
					seenE, seenO := make([]bool, len(e)), make([]bool, len(o))
					prevE, prevO := int64(-1), int64(-1)
					for _, p := range pairs {
						m := p.(al.Inputs)
						i, j := m["expected_index"].(int64), m["observed_index"].(int64)
						if i <= prevE || j <= prevO || i < 0 || i >= int64(len(e)) || j < 0 || j >= int64(len(o)) {
							t.Fatal("not ordered one-use pairs")
						}
						diff := o[j] - e[i]
						if diff < -early || diff > late || m["expected_tick"] != e[i] || m["observed_tick"] != o[j] || m["lag"] != diff {
							t.Fatal("wrong eligibility or ordinal")
						}
						seenE[i], seenO[j] = true, true
						prevE, prevO = i, j
					}
					for _, side := range []struct {
						rows  []any
						ticks []int64
						seen  []bool
					}{
						{r["unmatched_expected"].([]any), e, seenE}, {r["unmatched_observed"].([]any), o, seenO},
					} {
						prev := int64(-1)
						for _, raw := range side.rows {
							row := raw.(al.Inputs)
							i := row["index"].(int64)
							if i <= prev || i < 0 || i >= int64(len(side.ticks)) || side.seen[i] || row["tick"] != side.ticks[i] {
								t.Fatal("bad unmatched identity")
							}
							side.seen[i] = true
							prev = i
						}
						for _, found := range side.seen {
							if !found {
								t.Fatal("ordinal lost")
							}
						}
					}
				}
			}
		}
	}
	t.Logf("all %d ordered sequence/tolerance combinations match independent brute-force cardinality", len(sequences)*len(sequences)*16)
}

func TestEventTickMatchingLimitsAndCancel(t *testing.T) {
	refuse := func(name string, in al.Inputs, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got, err := matchEventTicks(t.Context(), in)
			if got != nil || !al.Is(err, code) {
				t.Fatalf("want %s/no output, got %v %v", code, got, err)
			}
		})
	}
	refuse("negative early", eventTickInputs([]int64{0}, nil, -1, 0), al.Invalid)
	refuse("negative late", eventTickInputs(nil, []int64{0}, 0, -1), al.Invalid)
	refuse("unsorted expected", eventTickInputs([]int64{2, 1}, nil, 0, 0), al.Invalid)
	refuse("unsorted observed", eventTickInputs(nil, []int64{2, 1}, 0, 0), al.Invalid)
	refuse("wrong element", al.Inputs{"expected": []any{true}, "observed": []any{}, "early": int64(0), "late": int64(0)}, al.Invalid)
	refuse("side cap expected", eventTickInputs(make([]int64, eventTickMatchMaxSide+1), nil, 0, 0), al.Limit)
	refuse("side cap observed", eventTickInputs(nil, make([]int64, eventTickMatchMaxSide+1), 0, 0), al.Limit)
	zero := make([]int64, eventTickMatchMaxSide)
	got, err := matchEventTicks(t.Context(), eventTickInputs(zero, zero, 0, 0))
	if err != nil || len(got.(al.Inputs)["pairs"].([]any)) != eventTickMatchMaxSide {
		t.Fatal("exact side cap", err)
	}
	// Find the last output that fits the byte cap using an independent
	// expected wire-size calculation for long exact signed integers.
	e, o := make([]int64, eventTickMatchMaxSide), make([]int64, eventTickMatchMaxSide)
	const value = int64(-1_000_000_000_000_000_000)
	for i := range e {
		e[i], o[i] = math.MinInt64, value
	}
	empty, err := json.Marshal(eventTickResult([]any{}, []any{}, []any{}))
	if err != nil {
		t.Fatal(err)
	}
	size := len(empty)
	limit := 0
	for i := range e {
		wire, err := json.Marshal(eventTickPair(int64(i), e[i], int64(i), o[i], o[i]-e[i]))
		if err != nil {
			t.Fatal(err)
		}
		n := len(wire)
		if i > 0 {
			n++
		}
		if size+n > eventTickMatchMaxOutput {
			break
		}
		size += n
		limit = i + 1
	}
	if limit <= 0 || limit >= eventTickMatchMaxSide {
		t.Fatal("bad output boundary fixture", limit)
	}
	got, err = matchEventTicks(t.Context(), eventTickInputs(e[:limit], o[:limit], 0, math.MaxInt64))
	if err != nil {
		t.Fatal("last allowed output", err)
	}
	raw, _ := json.Marshal(got)
	if len(raw) != size || len(raw) > eventTickMatchMaxOutput {
		t.Fatal("serialized output accounting", len(raw), size)
	}
	refuse("output byte cap", eventTickInputs(e[:limit+1], o[:limit+1], 0, math.MaxInt64), al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := matchEventTicks(ctx, eventTickInputs([]int64{0}, []int64{0}, 0, 0)); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel %v %v", got, err)
	}
}
