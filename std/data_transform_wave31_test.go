package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestDataTransformWave31Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	labels := []any{"a", "b"}
	cell := al.Inputs{"row": int64(0), "column": int64(1), "value": "2"}
	m := al.Inputs{"rows": labels, "columns": labels, "cells": []any{cell}}
	zero := al.Inputs{"rows": labels, "columns": labels, "cells": []any{}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_labeled_sparse_matrix_int", al.Inputs{"rows": labels, "columns": labels, "entries": []any{al.Inputs{"row": "a", "column": "b", "value": int64(2)}}}, m},
		{"records.materialize_labeled_sparse_matrix_int", al.Inputs{"matrix": m}, al.Inputs{"rows": labels, "columns": labels, "values": []any{[]any{"0", "2"}, []any{"0", "0"}}}},
		{"records.add_labeled_sparse_matrices_int", al.Inputs{"left": m, "right": al.Inputs{"rows": labels, "columns": labels, "cells": []any{al.Inputs{"row": int64(0), "column": int64(1), "value": "-2"}}}}, zero},
		{"records.multiply_labeled_sparse_matrices_int", al.Inputs{"left": m, "right": al.Inputs{"rows": labels, "columns": labels, "cells": []any{al.Inputs{"row": int64(1), "column": int64(0), "value": "3"}}}}, al.Inputs{"rows": labels, "columns": labels, "cells": []any{al.Inputs{"row": int64(0), "column": int64(0), "value": "6"}}}},
		{"records.slice_labeled_sparse_matrix_int", al.Inputs{"matrix": m, "rows": []any{"a"}, "columns": []any{"b"}}, al.Inputs{"rows": []any{"a"}, "columns": []any{"b"}, "cells": []any{al.Inputs{"row": int64(0), "column": int64(0), "value": "2"}}}},
		{"records.merge_labeled_sparse_matrix_tiles_int", al.Inputs{"tiles": []any{al.Inputs{"rows": []any{"a"}, "columns": []any{"b"}, "cells": []any{al.Inputs{"row": int64(0), "column": int64(0), "value": "2"}}}}, "rows": labels, "columns": labels}, m},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave31Refusals(t *testing.T) {
	m := al.Inputs{"rows": []any{"a"}, "columns": []any{"b"}, "cells": []any{al.Inputs{"row": int64(0), "column": int64(0), "value": "1"}}}
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{buildLabeledSparseMatrix, al.Inputs{"rows": []any{"a", "a"}, "columns": []any{}, "entries": []any{}}},
		{materializeLabeledSparseMatrix, al.Inputs{"matrix": al.Inputs{"rows": []any{"a"}, "columns": []any{"b"}, "cells": []any{al.Inputs{"row": int64(0), "column": int64(0), "value": "01"}}}}},
		{addLabeledSparseMatrices, al.Inputs{"left": m, "right": al.Inputs{"rows": []any{"b"}, "columns": []any{"b"}, "cells": []any{}}}},
		{multiplyLabeledSparseMatrices, al.Inputs{"left": m, "right": m}},
		{sliceLabeledSparseMatrix, al.Inputs{"matrix": m, "rows": []any{"missing"}, "columns": []any{}}},
		{mergeLabeledSparseMatrixTiles, al.Inputs{"tiles": []any{m, m}, "rows": []any{"a"}, "columns": []any{"b"}}},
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
