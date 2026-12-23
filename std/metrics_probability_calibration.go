package std

import (
	"context"
	"encoding/json"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	probabilityCalibrationMaxRows   = 8192
	probabilityCalibrationMaxBins   = 128
	probabilityCalibrationMaxOutput = 64 << 10
)

type probabilityCalibrationBin struct {
	count, positives int64
	scoreSum         big.Int
}

func registerProbabilityCalibration(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "metrics.binary_probability_calibration_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "scale": al.Int, "bins": al.Int},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: binaryProbabilityCalibration,
	})
}

// binaryProbabilityCalibration describes supplied outcomes and explicitly scaled
// forecast probabilities. It neither fits a calibration model nor interprets
// the sample as independent, held out, or representative.
func binaryProbabilityCalibration(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, rowsOK := in["rows"].([]any)
	scale, scaleOK := in["scale"].(int64)
	bins, binsOK := in["bins"].(int64)
	if !rowsOK || !scaleOK || !binsOK || scale <= 0 || bins <= 0 || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > probabilityCalibrationMaxRows || bins > probabilityCalibrationMaxBins {
		return nil, al.Reject(al.Limit)
	}
	buckets := make([]probabilityCalibrationBin, int(bins))
	scaleBig, binsBig := big.NewInt(scale), big.NewInt(bins)
	var squaredError, scoreBig, binIndex, difference big.Int
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, rowOK := item.(al.Inputs)
		score, scoreOK := row["score"].(int64)
		actual, actualOK := row["actual"].(bool)
		if !rowOK || len(row) != 2 || !scoreOK || !actualOK || score < 0 || score > scale {
			return nil, al.Reject(al.Invalid)
		}
		scoreBig.SetInt64(score)
		// Exact uniform bins: floor(score*bins/scale), except probability
		// one belongs to the final bin. big.Int prevents signed overflow.
		binIndex.Mul(&scoreBig, binsBig)
		binIndex.Quo(&binIndex, scaleBig)
		i := min(binIndex.Int64(), bins-1)
		b := &buckets[i]
		b.count++
		b.scoreSum.Add(&b.scoreSum, &scoreBig)
		difference.Set(&scoreBig)
		if actual {
			b.positives++
			difference.Sub(&difference, scaleBig)
		}
		difference.Mul(&difference, &difference)
		squaredError.Add(&squaredError, &difference)
	}
	ratio := func(n, d *big.Int) al.Inputs {
		v := new(big.Rat).SetFrac(n, d)
		return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
	}
	out := make([]any, 0, len(buckets))
	var count, denominator big.Int
	for i := range buckets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b := &buckets[i]
		var mean, observed any
		if b.count > 0 {
			count.SetInt64(b.count)
			denominator.Mul(scaleBig, &count)
			mean = ratio(&b.scoreSum, &denominator)
			observed = ratio(big.NewInt(b.positives), &count)
		}
		out = append(out, al.Inputs{
			"index": int64(i), "count": b.count, "positive_count": b.positives,
			"predicted_sum": b.scoreSum.String(), "mean_predicted_probability": mean,
			"observed_positive_fraction": observed,
		})
	}
	denominator.Mul(scaleBig, scaleBig)
	denominator.Mul(&denominator, count.SetInt64(int64(len(rows))))
	result := al.Inputs{
		"count": int64(len(rows)), "scale": scale,
		"brier": ratio(&squaredError, &denominator), "bins": out,
	}
	wire, err := json.Marshal(result)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(wire) > probabilityCalibrationMaxOutput {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
