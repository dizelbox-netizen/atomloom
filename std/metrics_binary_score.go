package std

import (
	"cmp"
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"slices"
)

const binaryScoreMaxRows = 1024

type binaryScoreBucket struct{ score, positives, negatives int64 }

func registerBinaryScoreMetrics(r *al.Registry) error {
	for _, op := range [...]struct {
		name string
		kind al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.binary_score_curve_int", al.Records, binaryScoreCurve},
		{"metrics.binary_score_auc_int", al.Object, binaryScoreAUC},
	} {
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: op.kind, Effect: al.Pure},
			Apply:      op.fn,
		}); err != nil {
			return err
		}
	}
	return nil
}

func collectBinaryScoreBuckets(ctx context.Context, raw []any) ([]binaryScoreBucket, int64, int64, error) {
	if ctx.Err() != nil {
		return nil, 0, 0, al.Reject(al.Canceled)
	}
	if len(raw) > binaryScoreMaxRows {
		return nil, 0, 0, al.Reject(al.Limit)
	}
	perScore := make(map[int64]binaryScoreBucket, len(raw))
	var positives int64
	for _, entry := range raw {
		if ctx.Err() != nil {
			return nil, 0, 0, al.Reject(al.Canceled)
		}
		row := entry.(al.Inputs)
		score, sOK := row["score"].(int64)
		actual, aOK := row["actual"].(bool)
		if len(row) != 2 || !sOK || !aOK {
			return nil, 0, 0, al.Reject(al.Invalid)
		}
		bucket := perScore[score]
		bucket.score = score
		if actual {
			bucket.positives++
			positives++
		} else {
			bucket.negatives++
		}
		perScore[score] = bucket
	}
	buckets := make([]binaryScoreBucket, 0, len(perScore))
	for _, v := range perScore {
		buckets = append(buckets, v)
	}
	slices.SortFunc(buckets, func(a, b binaryScoreBucket) int { return cmp.Compare(b.score, a.score) })
	return buckets, positives, int64(len(raw)) - positives, nil
}

func binaryScoreCurve(ctx context.Context, in al.Inputs) (any, error) {
	buckets, positives, negatives, err := collectBinaryScoreBuckets(ctx, in["rows"].([]any))
	if err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(buckets))
	var tp, fp int64
	for _, entry := range buckets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tp += entry.positives
		fp += entry.negatives
		rows = append(rows, al.Inputs{"threshold": entry.score, "true_positive": tp, "false_positive": fp,
			"true_negative": negatives - fp, "false_negative": positives - tp})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return rows, nil
}

func binaryScoreAUC(ctx context.Context, in al.Inputs) (any, error) {
	buckets, positives, negatives, err := collectBinaryScoreBuckets(ctx, in["rows"].([]any))
	if err != nil {
		return nil, err
	}
	var wins, ties, seenNegatives int64
	for _, entry := range buckets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		seenNegatives += entry.negatives
		wins += entry.positives * (negatives - seenNegatives)
		ties += entry.positives * entry.negatives
	}
	pairs := positives * negatives // At most 1024^2 / 4.
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"positives": positives, "negatives": negatives, "concordant_pairs": wins, "tied_pairs": ties,
		"discordant_pairs": pairs - wins - ties, "auc": confusionRate(2*wins+ties, 2*pairs)}, nil
}
