package aistrat

import (
	"context"
	"sort"
)

// Samples' feature values stay fixed throughout boosting. Cache only globally
// unique feature orders: their ordering is independent of subsampling and node
// partitioning. Tied features retain the old sort, including its input order,
// so prefix sums, thresholds and floating-point tie decisions remain exact.
type boostOrderCache struct {
	rows   int
	orders [][]int
}

func newBoostOrderCache(ctx context.Context, samples []sample, depth int) (*boostOrderCache, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if len(samples) < 2 || depth <= 0 {
		return nil, nil
	}
	cache := &boostOrderCache{rows: len(samples), orders: make([][]int, len(samples[0].x))}
	used := false
	for f := range cache.orders {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		ord := make([]int, len(samples))
		for i := range ord {
			ord[i] = i
		}
		sort.Slice(ord, func(i, j int) bool { return samples[ord[i]].x[f] < samples[ord[j]].x[f] })
		unique := true
		for i := 1; i < len(ord); i++ {
			if samples[ord[i-1]].x[f] == samples[ord[i]].x[f] {
				unique = false
				break
			}
		}
		if unique {
			cache.orders[f] = ord
			used = true
		}
	}
	if !used {
		return nil, workCheck(ctx)
	}
	return cache, workCheck(ctx)
}

func (c *boostOrderCache) subset(ctx context.Context, selected []int, mask []bool) ([][]int, error) {
	if c == nil {
		return nil, workCheck(ctx)
	}
	positions := make([]int, c.rows)
	for i := range positions {
		positions[i] = -1
	}
	for i, index := range selected {
		positions[index] = i
	}
	orders := make([][]int, len(c.orders))
	for f, cached := range c.orders {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if !mask[f] || cached == nil {
			continue
		}
		ord := make([]int, 0, len(selected))
		for _, index := range cached {
			if position := positions[index]; position >= 0 {
				ord = append(ord, position)
			}
		}
		orders[f] = ord
	}
	return orders, workCheck(ctx)
}

// Child indices follow splitBy's original sample order. Filtering an already
// sorted unique order is exact; it neither reorders sample sums nor uses RNG.
func partitionBoostOrders(ctx context.Context, samples []sample, feat int, threshold float64, orders [][]int) ([][]int, [][]int, error) {
	if orders == nil {
		return nil, nil, workCheck(ctx)
	}
	positions := make([]int, len(samples))
	leftCount, rightCount := 0, 0
	for i, s := range samples {
		if s.x[feat] <= threshold {
			leftCount++
			positions[i] = leftCount
		} else {
			rightCount++
			positions[i] = -rightCount
		}
	}
	left, right := make([][]int, len(orders)), make([][]int, len(orders))
	for f, order := range orders {
		if err := workCheck(ctx); err != nil {
			return nil, nil, err
		}
		if order == nil {
			continue
		}
		left[f], right[f] = make([]int, 0, leftCount), make([]int, 0, rightCount)
		for _, index := range order {
			position := positions[index]
			if position > 0 {
				left[f] = append(left[f], position-1)
			} else {
				right[f] = append(right[f], -position-1)
			}
		}
	}
	return left, right, workCheck(ctx)
}
