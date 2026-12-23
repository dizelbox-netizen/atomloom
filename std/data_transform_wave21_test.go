package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave21Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{al.Inputs{"g": "a", "v": nil}, al.Inputs{"g": "b", "v": false}, al.Inputs{"g": "a", "v": nil}, al.Inputs{"g": "a", "v": false}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.select_keyset_page", al.Inputs{"rows": []any{al.Inputs{"id": int64(0)}, al.Inputs{"id": int64(1)}, al.Inputs{"id": int64(2)}}, "key_fields": []any{"id"}, "key_kinds": []any{"int64"}, "cursor": []any{int64(0)}, "limit": int64(1)}, al.Inputs{"rows": []any{al.Inputs{"id": int64(1)}}, "has_more": true, "next_cursor": []any{int64(1)}}},
		{"records.build_scalar_postings", al.Inputs{"rows": rows, "field": "v"}, []any{al.Inputs{"value": nil, "ordinals": []any{int64(0), int64(2)}}, al.Inputs{"value": false, "ordinals": []any{int64(1), int64(3)}}}},
		{"records.query_posting_quorum", al.Inputs{"postings": []any{[]any{int64(0), int64(2)}, []any{int64(2)}}, "universe_count": int64(3), "quorum": int64(2)}, []any{al.Inputs{"ordinal": int64(2), "support_count": int64(2), "posting_ordinals": []any{int64(0), int64(1)}}}},
		{"records.match_grouped_scalar_patterns", al.Inputs{"rows": rows, "group_field": "g", "value_field": "v", "pattern": []any{nil, nil}}, []any{al.Inputs{"key": "a", "ordinals": []any{int64(0), int64(2)}}}},
		{"records.enumerate_group_windows", al.Inputs{"rows": rows, "group_field": "g", "width": int64(2), "stride": int64(1)}, []any{al.Inputs{"key": "a", "ordinals": []any{int64(0), int64(2)}}, al.Inputs{"key": "a", "ordinals": []any{int64(2), int64(3)}}}},
		{"records.group_transition_matrix", al.Inputs{"rows": rows, "group_field": "g", "value_field": "v"}, []any{al.Inputs{"key": "a", "from": nil, "to": nil, "count": int64(1), "outgoing_count": int64(2)}, al.Inputs{"key": "a", "from": nil, "to": false, "count": int64(1), "outgoing_count": int64(2)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave21Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{selectKeysetPage, al.Inputs{"rows": []any{al.Inputs{"id": int64(1)}, al.Inputs{"id": int64(1)}}, "key_fields": []any{"id"}, "key_kinds": []any{"int64"}, "cursor": []any{}, "limit": int64(1)}},
		{buildScalarPostings, al.Inputs{"rows": []any{al.Inputs{}}, "field": "v"}},
		{queryPostingQuorum, al.Inputs{"postings": []any{[]any{int64(0), int64(0)}}, "universe_count": int64(1), "quorum": int64(1)}},
		{matchGroupedScalarPatterns, al.Inputs{"rows": []any{}, "group_field": "g", "value_field": "v", "pattern": []any{}}},
		{enumerateGroupWindows, al.Inputs{"rows": []any{}, "group_field": "g", "width": int64(0), "stride": int64(1)}},
		{groupTransitionMatrix, al.Inputs{"rows": []any{al.Inputs{"g": "a"}}, "group_field": "g", "value_field": "v"}},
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
