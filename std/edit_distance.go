package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const editDistanceBytes = 8192
const editDistanceRunes = 2048
const editDistanceCells = 1 << 20

func registerEditDistance(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "text.edit_distance", Version: "1.0.0", Inputs: al.Ports{"left": al.String, "right": al.String}, Output: al.Int, Effect: al.Pure},
		Apply:      textEditDistance,
	})
}

// textEditDistance counts insertions, deletions and substitutions of Unicode
// scalar values with unit cost; transposition is not a primitive operation.
func textEditDistance(ctx context.Context, in al.Inputs) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, b := in["left"].(string), in["right"].(string)
	if len(a) > editDistanceBytes || len(b) > editDistanceBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(a) || !utf8.ValidString(b) {
		return nil, al.Reject(al.Invalid)
	}
	m, n := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
	if m > editDistanceRunes || n > editDistanceRunes || m*n > editDistanceCells {
		return nil, al.Reject(al.Limit)
	}
	if n > m {
		a, b, m, n = b, a, n, m
	}
	if n == 0 || a == b {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if n == 0 {
			return int64(m), nil
		}
		return int64(0), nil
	}
	short := []rune(b)
	row := make([]int, n+1)
	for j := range row {
		row[j] = j
	}
	i := 0
	for _, left := range a {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		i++
		diagonal := row[0]
		row[0] = i
		for j, right := range short {
			top := row[j+1]
			cost := 0
			if left != right {
				cost = 1
			}
			row[j+1] = min(top+1, row[j]+1, diagonal+cost)
			diagonal = top
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return int64(row[n]), nil
}
