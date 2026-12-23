package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave27Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	before := []any{al.Inputs{"entity": "e", "members": []any{"a", "b"}}}
	after := []any{al.Inputs{"entity": "x", "members": []any{"a"}}, al.Inputs{"entity": "y", "members": []any{"b"}}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.generate_compound_block_candidates", al.Inputs{"left": []any{al.Inputs{"x": int64(1)}, al.Inputs{"x": nil}}, "right": []any{al.Inputs{"x": int64(1)}, al.Inputs{"x": nil}}, "passes": []any{al.Inputs{"name": "p", "left_fields": []any{"x"}, "right_fields": []any{"x"}}}}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "passes": []any{"p"}}}},
		{"records.score_candidate_field_evidence_int", al.Inputs{"left": []any{al.Inputs{"x": false}}, "right": []any{al.Inputs{"x": int64(0)}}, "pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0)}}, "rules": []any{al.Inputs{"left_field": "x", "right_field": "x", "match_weight": int64(2), "mismatch_weight": int64(-1)}}}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0), "score": "-1", "matches": int64(0), "mismatches": int64(1), "incomparable": int64(0)}}},
		{"records.resolve_constrained_entity_links", al.Inputs{"nodes": []any{al.Inputs{"id": "a", "source": "s"}, al.Inputs{"id": "b", "source": "t"}, al.Inputs{"id": "c", "source": "s"}}, "edges": []any{al.Inputs{"left": "a", "right": "b", "score": int64(2)}, al.Inputs{"left": "b", "right": "c", "score": int64(1)}}, "cannot_link": []any{}}, al.Inputs{"entities": []any{al.Inputs{"entity": "a", "members": []any{"a", "b"}}, al.Inputs{"entity": "c", "members": []any{"c"}}}, "decisions": []any{al.Inputs{"ordinal": int64(0), "status": "accepted"}, al.Inputs{"ordinal": int64(1), "status": "source_conflict"}}}},
		{"records.compare_entity_partitions", al.Inputs{"before": before, "after": after}, []any{al.Inputs{"before": "e", "after": "x", "overlap": int64(1), "before_size": int64(2), "after_size": int64(1), "kind": "split"}, al.Inputs{"before": "e", "after": "y", "overlap": int64(1), "before_size": int64(2), "after_size": int64(1), "kind": "split"}}},
		{"records.assign_entity_continuity_labels", al.Inputs{"before": before, "after": after, "min_overlap": int64(1)}, []any{al.Inputs{"entity": "x", "previous_entity": nil, "best_overlap": int64(1)}, al.Inputs{"entity": "y", "previous_entity": nil, "best_overlap": int64(1)}}},
		{"records.materialize_entity_field_evidence", al.Inputs{"rows": []any{al.Inputs{"id": "b"}, al.Inputs{"id": "a", "x": nil}}, "entities": before, "id_field": "id", "fields": []any{"x"}}, []any{al.Inputs{"entity": "e", "field": "x", "values": []any{al.Inputs{"value": nil, "ordinals": []any{int64(1)}}}, "missing": []any{int64(0)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave27Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{generateCompoundBlockCandidates, al.Inputs{"left": []any{}, "right": []any{}, "passes": []any{}}},
		{scoreCandidateFieldEvidence, al.Inputs{"left": []any{}, "right": []any{}, "pairs": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0)}}, "rules": []any{al.Inputs{"left_field": "x", "right_field": "x", "match_weight": int64(1), "mismatch_weight": int64(0)}}}},
		{resolveConstrainedEntityLinks, al.Inputs{"nodes": []any{al.Inputs{"id": "a", "source": "s"}}, "edges": []any{al.Inputs{"left": "a", "right": "a", "score": int64(1)}}, "cannot_link": []any{}}},
		{compareEntityPartitions, al.Inputs{"before": []any{al.Inputs{"entity": "e", "members": []any{"a"}}}, "after": []any{}}},
		{assignEntityContinuityLabels, al.Inputs{"before": []any{}, "after": []any{}, "min_overlap": int64(0)}},
		{materializeEntityFieldEvidence, al.Inputs{"rows": []any{}, "entities": []any{al.Inputs{"entity": "e", "members": []any{"a"}}}, "id_field": "id", "fields": []any{"x"}}},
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
