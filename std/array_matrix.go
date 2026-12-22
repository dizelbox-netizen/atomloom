package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	arrayMatrixSideLimit = 512
	arrayMatrixCellLimit = 16384
	arrayMatrixByteLimit = 1 << 20
)

func registerArrayMatrix(r *al.Registry) error {
	ports := al.Ports{"rows": al.Array}
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"array.matrix_shape", ports, al.Object, arrayMatrixShape},
		{"array.matrix_transpose", ports, al.Array, arrayMatrixTranspose},
		{"array.matrix_columns", al.Ports{"rows": al.Array, "columns": al.Array}, al.Array, arrayMatrixColumns},
	} {
		if e := add(r, op.name, op.in, op.out, op.run); e != nil {
			return e
		}
	}
	return nil
}

func arrayMatrixBound(value []any) error {
	raw, e := json.Marshal(value)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(raw) > arrayMatrixByteLimit {
		return al.Reject(al.Limit)
	}
	return nil
}

func arrayMatrixRect(in al.Inputs) ([][]any, int, error) {
	values := in["rows"].([]any)
	if len(values) > arrayMatrixSideLimit {
		return nil, 0, al.Reject(al.Limit)
	}
	rows := make([][]any, 0, len(values))
	width := 0
	for i, v := range values {
		row, ok := v.([]any)
		if !ok || len(row) == 0 {
			return nil, 0, al.Reject(al.Invalid)
		}
		if i == 0 {
			width = len(row)
			if width > arrayMatrixSideLimit || width*len(values) > arrayMatrixCellLimit {
				return nil, 0, al.Reject(al.Limit)
			}
		} else if len(row) != width {
			return nil, 0, al.Reject(al.Invalid)
		}
		rows = append(rows, row)
	}
	if e := arrayMatrixBound(values); e != nil {
		return nil, 0, e
	}
	return rows, width, nil
}

func arrayMatrixShape(in al.Inputs) (any, error) {
	rows, w, e := arrayMatrixRect(in)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"rows": int64(len(rows)), "columns": int64(w)}, nil
}

func arrayMatrixTranspose(in al.Inputs) (any, error) {
	rows, w, e := arrayMatrixRect(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, w)
	for i := range out {
		row := make([]any, len(rows))
		for j, source := range rows {
			row[j] = source[i]
		}
		out[i] = row
	}
	if e = arrayMatrixBound(out); e != nil {
		return nil, e
	}
	return out, nil
}

func arrayMatrixColumns(in al.Inputs) (any, error) {
	cols := in["columns"].([]any)
	if len(cols) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(cols) > arrayMatrixSideLimit {
		return nil, al.Reject(al.Limit)
	}
	rows, w, e := arrayMatrixRect(in)
	if e != nil {
		return nil, e
	}
	indices := make([]int, 0, len(cols))
	seen := make(map[int64]bool, len(cols))
	for _, value := range cols {
		n, ok := value.(int64)
		if !ok || n < 0 || n >= int64(w) || seen[n] {
			return nil, al.Reject(al.Invalid)
		}
		seen[n] = true
		indices = append(indices, int(n))
	}
	out := make([]any, len(rows))
	for i, source := range rows {
		row := make([]any, len(indices))
		for j, col := range indices {
			row[j] = source[col]
		}
		out[i] = row
	}
	if e = arrayMatrixBound(out); e != nil {
		return nil, e
	}
	return out, nil
}
