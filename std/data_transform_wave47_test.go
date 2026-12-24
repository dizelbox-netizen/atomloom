package std

import (
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave47Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
		bad  bool
	}{
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "c", "tick": int64(6), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(4), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(3), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(0), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(3), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(2), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(1), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, []any{al.Inputs{"entity": "e", "left_source": "a", "right_source": "b", "left_only": int64(1), "right_only": int64(1), "agreed": int64(1), "disagreed": int64(3)}, al.Inputs{"entity": "e", "left_source": "a", "right_source": "c", "left_only": int64(5), "right_only": int64(1), "agreed": int64(0), "disagreed": int64(0)}, al.Inputs{"entity": "e", "left_source": "b", "right_source": "c", "left_only": int64(5), "right_only": int64(1), "agreed": int64(0), "disagreed": int64(0)}}, false},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{}}, []any{}, false},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(-9223372036854775808), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(9223372036854775807), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(-1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(9223372036854775807), "value": "y"}}}, []any{al.Inputs{"entity": "e", "left_source": "a", "right_source": "b", "left_only": int64(1), "right_only": int64(1), "agreed": int64(1), "disagreed": int64(0)}}, false},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": true, "value": "x"}}}, nil, true},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": ""}}}, nil, true},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.group_source_pair_capture_agreement_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x", "extra": int64(0)}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "c", "tick": int64(6), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(4), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(3), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(0), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(3), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(2), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(1), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, []any{al.Inputs{"entity": "e", "left_source": "a", "right_source": "b", "first_tick": int64(0), "last_tick": int64(1), "joint_disagreement_count": int64(2)}, al.Inputs{"entity": "e", "left_source": "a", "right_source": "b", "first_tick": int64(3), "last_tick": int64(3), "joint_disagreement_count": int64(1)}}, false},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{}}, []any{}, false},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(-9223372036854775808), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(9223372036854775807), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(-1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(9223372036854775807), "value": "y"}}}, []any{}, false},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": true, "value": "x"}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": ""}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_conflict_capture_runs_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x", "extra": int64(0)}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "c", "tick": int64(6), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(4), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(3), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(0), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(3), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(2), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(1), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, []any{al.Inputs{"entity": "e", "source": "a", "first_tick": int64(0), "middle_tick": int64(1), "last_tick": int64(2), "returned_value": "x", "middle_value": "y"}, al.Inputs{"entity": "e", "source": "a", "first_tick": int64(1), "middle_tick": int64(2), "last_tick": int64(3), "returned_value": "y", "middle_value": "x"}}, false},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{}}, []any{}, false},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(-9223372036854775808), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(9223372036854775807), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(-1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(9223372036854775807), "value": "y"}}}, []any{}, false},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": true, "value": "x"}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": ""}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.audit_source_value_reversals_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x", "extra": int64(0)}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "c", "tick": int64(6), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(4), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(3), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(0), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(5), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(3), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(2), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(1), "value": "y"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, []any{}, false},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{}}, []any{}, false},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(-9223372036854775808), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(9223372036854775807), "value": "y"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(-1), "value": "x"}, al.Inputs{"entity": "e", "source": "b", "tick": int64(9223372036854775807), "value": "y"}}}, []any{al.Inputs{"entity": "e", "left_source": "a", "right_source": "b", "before_value": "x", "after_value": "y", "left_before_tick": int64(-9223372036854775808), "left_after_tick": int64(9223372036854775807), "right_before_tick": int64(-1), "right_after_tick": int64(9223372036854775807), "overlap_start_exclusive": int64(-1), "overlap_end_inclusive": int64(9223372036854775807)}}, false},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}, al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": true, "value": "x"}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": ""}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "", "source": "a", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "", "tick": int64(0), "value": "x"}}}, nil, true},
		{"records.project_source_transition_pair_overlaps_int", al.Inputs{"rows": []any{al.Inputs{"entity": "e", "source": "a", "tick": int64(0), "value": "x", "extra": int64(0)}}}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if tc.bad {
				if e == nil || got != nil {
					t.Fatalf("accepted invalid: %#v", got)
				}
				return
			}
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, err %v, want %#v", got, e, tc.want)
			}
		})
	}
}
