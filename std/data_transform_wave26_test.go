package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave26Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	keys := []any{"a"}
	ticks := []any{int64(0), int64(1), int64(2)}
	rows := []any{al.Inputs{"key": "a", "at": int64(0), "status": "present"}, al.Inputs{"key": "a", "at": int64(1), "status": "unknown"}, al.Inputs{"key": "a", "at": int64(2), "status": "absent"}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.materialize_snapshot_presence_int", al.Inputs{"keys": keys, "snapshots": []any{al.Inputs{"at": int64(0), "complete": true}, al.Inputs{"at": int64(1), "complete": false}, al.Inputs{"at": int64(2), "complete": true}}, "observed": []any{al.Inputs{"key": "a", "at": int64(0)}}}, rows},
		{"records.extract_presence_spell_windows_int", al.Inputs{"keys": keys, "ticks": ticks, "rows": rows, "end": int64(3)}, []any{al.Inputs{"key": "a", "start": int64(0), "end": int64(1), "present_count": int64(1), "boundary": "unknown"}}},
		{"records.count_snapshot_presence_transitions_int", al.Inputs{"keys": keys, "ticks": ticks, "rows": rows}, []any{al.Inputs{"before": int64(0), "after": int64(1), "gained": int64(0), "lost": int64(0), "retained": int64(0), "absent": int64(0), "unknown": int64(1)}, al.Inputs{"before": int64(1), "after": int64(2), "gained": int64(0), "lost": int64(0), "retained": int64(0), "absent": int64(0), "unknown": int64(1)}}},
		{"records.build_observed_presence_cohorts_int", al.Inputs{"keys": keys, "ticks": ticks, "rows": rows}, []any{al.Inputs{"cohort": int64(0), "at": int64(0), "cohort_size": int64(1), "present": int64(1), "absent": int64(0), "unknown": int64(0)}, al.Inputs{"cohort": int64(0), "at": int64(1), "cohort_size": int64(1), "present": int64(0), "absent": int64(0), "unknown": int64(1)}, al.Inputs{"cohort": int64(0), "at": int64(2), "cohort_size": int64(1), "present": int64(0), "absent": int64(1), "unknown": int64(0)}}},
		{"records.align_ranked_list_positions", al.Inputs{"before": []any{"a", "b"}, "after": []any{"b", "c"}}, []any{al.Inputs{"key": "a", "before": int64(0), "after": nil, "status": "removed"}, al.Inputs{"key": "b", "before": int64(1), "after": int64(0), "status": "moved"}, al.Inputs{"key": "c", "before": nil, "after": int64(1), "status": "added"}}},
		{"records.plan_keyed_rank_reorder", al.Inputs{"before": []any{"a", "b", "c"}, "after": []any{"b", "c", "a"}}, al.Inputs{"kept": []any{"b", "c"}, "moves": []any{al.Inputs{"key": "a", "from": int64(0), "to": int64(2)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave26Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{materializeSnapshotPresence, al.Inputs{"keys": []any{"a"}, "snapshots": []any{al.Inputs{"at": int64(1), "complete": true}}, "observed": []any{al.Inputs{"key": "b", "at": int64(1)}}}},
		{extractPresenceSpellWindows, al.Inputs{"keys": []any{"a"}, "ticks": []any{int64(1)}, "rows": []any{al.Inputs{"key": "a", "at": int64(1), "status": "present"}}, "end": int64(1)}},
		{countSnapshotPresenceTransitions, al.Inputs{"keys": []any{"a"}, "ticks": []any{int64(1)}, "rows": []any{}}},
		{buildObservedPresenceCohorts, al.Inputs{"keys": []any{"a"}, "ticks": []any{int64(1)}, "rows": []any{al.Inputs{"key": "a", "at": int64(1), "status": "sold"}}}},
		{alignRankedListPositions, al.Inputs{"before": []any{"a", "a"}, "after": []any{}}},
		{planKeyedRankReorder, al.Inputs{"before": []any{"a"}, "after": []any{"b"}}},
	} {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatal("accepted invalid input")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel: %v", e)
		}
	}
}
