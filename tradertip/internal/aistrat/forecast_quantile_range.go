package aistrat

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
)

const (
	quantileRangeLookback     = 9
	quantileRangeFeatureCount = 16
	quantileRangeScope        = "research_chart_quantile_range"
)

//go:embed forecast_quantile_range.json
var quantileRangeArtifact []byte

type quantileTreeNode struct {
	Feature int     `json:"f"`
	Cut     float64 `json:"cut"`
	Left    int     `json:"left"`
	Right   int     `json:"right"`
	Value   float64 `json:"value"`
}

type quantileRangeAnchor struct {
	Minute     int
	Adjustment float64
	Forests    [3][][]quantileTreeNode
}

type quantileRangeCoverage struct {
	Minute   int
	Min, Max float64
}

type quantileRangeModel struct {
	Schema       string
	ReviewedFrom string
	RegisteredAt time.Time
	Sessions     int
	Horizons     []quantileRangeCoverage
	Anchors      []quantileRangeAnchor
}

func loadQuantileRangeModel() (*quantileRangeModel, error) {
	const expected = "97c2a4326741eeb6c68137bbf1cec1419cbd58a75b140c32186f8459d9cc90b3"
	var model quantileRangeModel
	if fmt.Sprintf("%x", sha256.Sum256(quantileRangeArtifact)) != expected || json.Unmarshal(quantileRangeArtifact, &model) != nil {
		return nil, fmt.Errorf("quantile range differs from the evaluated artifact")
	}
	if model.Schema != "tradertip-m5-quantile-curve-v1" || model.ReviewedFrom != "2026-11-12" || model.RegisteredAt.IsZero() ||
		model.Sessions != 105 || len(model.Horizons) != 12 || len(model.Anchors) != 3 {
		return nil, fmt.Errorf("invalid quantile range metadata")
	}
	for i, h := range model.Horizons {
		if h.Minute != 5*(i+1) || !coreFinite(h.Min) || !coreFinite(h.Max) || h.Min < 0 || h.Max > 1 || h.Min > h.Max {
			return nil, fmt.Errorf("invalid coverage for quantile range horizon %d", h.Minute)
		}
	}
	for i, anchor := range model.Anchors {
		if anchor.Minute != [...]int{5, 30, 60}[i] || !coreFinite(anchor.Adjustment) || anchor.Adjustment < 0 {
			return nil, fmt.Errorf("invalid quantile range anchor %d", anchor.Minute)
		}
		for _, forest := range anchor.Forests {
			if len(forest) != 72 {
				return nil, fmt.Errorf("invalid quantile forest size")
			}
			for _, tree := range forest {
				if !validQuantileTree(tree) {
					return nil, fmt.Errorf("invalid numeric tree in quantile range")
				}
			}
		}
	}
	return &model, nil
}

func validQuantileTree(tree []quantileTreeNode) bool {
	if len(tree) == 0 || len(tree) > 29 {
		return false
	}
	for i, node := range tree {
		if node.Feature == -1 {
			if !coreFinite(node.Value) {
				return false
			}
			continue
		}
		if node.Feature < 0 || node.Feature >= quantileRangeFeatureCount || !coreFinite(node.Cut) ||
			node.Left <= i || node.Right <= node.Left || node.Right >= len(tree) {
			return false
		}
	}
	return true
}

func quantileRangeFeatures(window []BarRecord, anchor time.Time, scale float64) ([quantileRangeFeatureCount]float64, bool) {
	var result [quantileRangeFeatureCount]float64
	if len(window) != quantileRangeLookback || !coreFinite(scale) || scale <= 0 {
		return result, false
	}
	var oldVolumes [quantileRangeLookback - 1]float64
	for i, row := range window {
		if !validObservationBar(row.Bar) {
			return result, false
		}
		if i < len(oldVolumes) {
			oldVolumes[i] = row.Bar.Volume
		}
		if i > 0 {
			result[i-1] = (math.Log(row.Bar.Close) - math.Log(window[i-1].Bar.Close)) / scale
		}
	}
	last := window[len(window)-1].Bar
	slices.Sort(oldVolumes[:])
	medianVolume := (oldVolumes[3] + oldVolumes[4]) / 2
	var volume, signedVolume float64
	for _, row := range window[len(window)-3:] {
		volume += row.Bar.Volume
		signedVolume += rangeCloseLocation(row.Bar) * row.Bar.Volume
	}
	if medianVolume <= 0 || volume <= 0 || !coreFinite(medianVolume) || !coreFinite(volume) {
		return result, false
	}
	location := rangeCloseLocation(last)
	activity := math.Log1p(math.Min(last.Volume/medianVolume, 4)) - math.Log(2)
	result[8] = math.Min(4, math.Max(-4, math.Log(last.Close/last.Open)/scale))
	result[9] = location
	result[10] = math.Min(4, math.Max(0, math.Log(last.High/last.Low)/scale))
	result[11] = activity
	result[12] = activity * location
	result[13] = signedVolume / volume
	result[14] = math.Log(scale)
	clock := anchor.In(mskZone)
	result[15] = float64(clock.Hour()*60 + clock.Minute())
	for _, x := range result {
		if !coreFinite(x) {
			return result, false
		}
	}
	return result, true
}

func rangeCloseLocation(bar Bar) float64 {
	if bar.High == bar.Low {
		return 0
	}
	return (2*bar.Close - bar.High - bar.Low) / (bar.High - bar.Low)
}

func (anchor quantileRangeAnchor) bounds(features [quantileRangeFeatureCount]float64) [2]float64 {
	var quantiles [3]float64
	for i, forest := range anchor.Forests {
		for _, tree := range forest {
			node := tree[0]
			for node.Feature >= 0 {
				if features[node.Feature] <= node.Cut {
					node = tree[node.Left]
				} else {
					node = tree[node.Right]
				}
			}
			quantiles[i] += node.Value
		}
	}
	slices.Sort(quantiles[:])
	return [2]float64{quantiles[0] - anchor.Adjustment, quantiles[2] + anchor.Adjustment}
}

func (m *quantileRangeModel) bands(features [quantileRangeFeatureCount]float64) []priceRangeBand {
	anchors := [3][2]float64{m.Anchors[0].bounds(features), m.Anchors[1].bounds(features), m.Anchors[2].bounds(features)}
	bands := make([]priceRangeBand, 0, len(m.Horizons))
	left, right := 0, 1
	for _, h := range m.Horizons {
		if h.Minute > m.Anchors[right].Minute {
			left, right = 1, 2
		}
		from, to := m.Anchors[left].Minute, m.Anchors[right].Minute
		fromRoot, toRoot := math.Sqrt(float64(from)), math.Sqrt(float64(to))
		weight := (math.Sqrt(float64(h.Minute)) - fromRoot) / (toRoot - fromRoot)
		lo := anchors[left][0] + weight*(anchors[right][0]-anchors[left][0])
		hi := anchors[left][1] + weight*(anchors[right][1]-anchors[left][1])
		bands = append(bands, priceRangeBand{Minute: h.Minute, Lo: lo, Hi: hi, CoverageMin: h.Min, CoverageMax: h.Max})
	}
	return bands
}
