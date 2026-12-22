package std

import (
	"context"
	"math"
	"os"
	"reflect"
	"strconv"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestObservationHistory(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(subs, reports []any) (any, error) {
		return c.Invoke(context.Background(), "records.observation_history@1.0.0", al.Inputs{"subjects": subs, "reports": reports}, al.Limits{})
	}
	read := func(file string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/observation-history/" + file)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	input := read("input.json")
	v, e := call(input["subjects"].([]any), input["reports"].([]any))
	if e != nil || !reflect.DeepEqual(v, read("expected.json")["evidence"]) {
		t.Fatal(v, e)
	}
	sub := func(scope, id string) al.Inputs { return al.Inputs{"scope": scope, "id": id} }
	rep := func(scope string, at int64, complete bool, seen []any) al.Inputs {
		return al.Inputs{"scope": scope, "at": at, "complete": complete, "seen": seen}
	}
	s := sub("k", "a")
	cursor := rep("k", math.MinInt64, false, []any{"a"})
	complete := rep("k", math.MaxInt64, true, []any{})
	v, e = call([]any{s}, []any{complete, cursor})
	if e != nil {
		t.Fatal(e)
	}
	out := v.([]any)[0].(al.Inputs)
	if out["latest_evidence"] != "not_seen_complete" || out["complete_misses_after_seen"] != int64(1) || out["last_seen"] != int64(math.MinInt64) {
		t.Fatal(out)
	}
	for _, tc := range []struct {
		subs, reps []any
		code       al.Code
	}{
		{[]any{s, s}, []any{}, al.Conflict},
		{[]any{s}, []any{cursor, rep("k", math.MinInt64, true, []any{})}, al.Conflict},
		{[]any{s}, []any{rep("untracked", 0, false, []any{"q", "q"})}, al.Conflict},
		{[]any{s}, []any{rep("k", 0, false, []any{int64(1)})}, al.Invalid},
		{[]any{s}, []any{al.Inputs{"scope": "k", "at": int64(1), "complete": "true", "seen": []any{}}}, al.Invalid},
		{[]any{s}, []any{al.Inputs{"scope": "k", "at": "1", "complete": false, "seen": []any{}}}, al.Invalid},
	} {
		if v, e := call(tc.subs, tc.reps); v != nil || !al.Is(e, tc.code) {
			t.Fatal(v, e, tc.code)
		}
	}
	manySubs, manyReports := make([]any, observationMaxRows), make([]any, 257)
	for i := range manySubs {
		manySubs[i] = sub("k", strconv.Itoa(i))
	}
	for i := range manyReports {
		manyReports[i] = rep("k", int64(i), false, []any{})
	}
	if v, e := call(manySubs, manyReports); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	ids := make([]any, observationMaxIDs+1)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}
	if v, e := call([]any{s}, []any{rep("untracked", 0, false, ids)}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
