package std

import (
	"cmp"
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const pairedOrderMaxRows = 512

func registerPairedOrder(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "metrics.paired_order_agreement_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure,
		},
		Apply: pairedOrderAgreement,
	})
}

func pairedOrderAgreement(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["rows"].([]any)
	if len(raw) > pairedOrderMaxRows {
		return nil, al.Reject(al.Limit)
	}
	type pair struct{ left, right int64 }
	rows := make([]pair, 0, len(raw))
	for _, item := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		left, okLeft := row["left"].(int64)
		right, okRight := row["right"].(int64)
		if len(row) != 2 || !okLeft || !okRight {
			return nil, al.Reject(al.Invalid)
		}
		rows = append(rows, pair{left, right})
	}

	var concordant, discordant, leftTie, rightTie, bothTied int64
	for i, a := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range rows[i+1:] {
			l, r := cmp.Compare(a.left, b.left), cmp.Compare(a.right, b.right)
			switch {
			case l == 0 && r == 0:
				bothTied++
			case l == 0:
				leftTie++
			case r == 0:
				rightTie++
			case l == r:
				concordant++
			default:
				discordant++
			}
		}
	}
	comparable := concordant + discordant
	var agreement any
	if comparable != 0 {
		num := concordant - discordant
		abs := num
		if abs < 0 {
			abs = -abs
		}
		for b := comparable; b != 0; {
			abs, b = b, abs%b
		}
		agreement = al.Inputs{"numerator": num / abs, "denominator": comparable / abs}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{
		"row_count": int64(len(rows)), "pair_count": comparable + leftTie + rightTie + bothTied,
		"concordant": concordant, "discordant": discordant,
		"left_tie_only": leftTie, "right_tie_only": rightTie, "both_tied": bothTied,
		"comparable_agreement": agreement,
	}, nil
}
