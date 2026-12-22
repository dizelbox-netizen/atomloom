package std

import (
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	bipartiteSideLimit = 512
	bipartiteEdgeLimit = 8192
	bipartiteIDBytes   = 128
)

func registerBipartiteMatch(r *al.Registry) error {
	return add(r, "graph.bipartite_match", al.Ports{"left": al.Array, "right": al.Array, "edges": al.Records}, al.Object, bipartiteMatch)
}

func bipartiteIDs(v []any) ([]string, map[string]int, error) {
	ids := make([]string, 0, len(v))
	byID := make(map[string]int, len(v))
	for _, value := range v {
		id, ok := value.(string)
		if !ok || id == "" || !utf8.ValidString(id) {
			return nil, nil, al.Reject(al.Invalid)
		}
		if len(id) > bipartiteIDBytes {
			return nil, nil, al.Reject(al.Limit)
		}
		if _, ok := byID[id]; ok {
			return nil, nil, al.Reject(al.Invalid)
		}
		byID[id] = 0
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for i, id := range ids {
		byID[id] = i
	}
	return ids, byID, nil
}

func bipartiteMatch(in al.Inputs) (any, error) {
	rawL, rawR, edges := in["left"].([]any), in["right"].([]any), in["edges"].([]any)
	if len(rawL) > bipartiteSideLimit || len(rawR) > bipartiteSideLimit || len(edges) > bipartiteEdgeLimit {
		return nil, al.Reject(al.Limit)
	}
	left, li, e := bipartiteIDs(rawL)
	if e != nil {
		return nil, e
	}
	right, ri, e := bipartiteIDs(rawR)
	if e != nil {
		return nil, e
	}
	adjacent := make([][]int, len(left))
	seen := make(map[[2]int]struct{}, len(edges))
	for _, value := range edges {
		row := value.(al.Inputs)
		a, aOK := row["left"].(string)
		b, bOK := row["right"].(string)
		i, okL := li[a]
		j, okR := ri[b]
		if len(row) != 2 || !aOK || !bOK || !okL || !okR {
			return nil, al.Reject(al.Invalid)
		}
		edge := [2]int{i, j}
		if _, dup := seen[edge]; dup {
			return nil, al.Reject(al.Invalid)
		}
		seen[edge] = struct{}{}
		adjacent[i] = append(adjacent[i], j)
	}
	for _, out := range adjacent {
		slices.Sort(out)
	}
	lMate, rMate := bipartiteAugment(adjacent, len(right))
	pairs := make([]any, 0, min(len(left), len(right)))
	unmatchedL, unmatchedR := make([]any, 0, len(left)), make([]any, 0, len(right))
	for i, j := range lMate {
		if j < 0 {
			unmatchedL = append(unmatchedL, left[i])
			continue
		}
		pairs = append(pairs, al.Inputs{"left": left[i], "right": right[j]})
	}
	for j, i := range rMate {
		if i < 0 {
			unmatchedR = append(unmatchedR, right[j])
		}
	}
	return al.Inputs{"pairs": pairs, "unmatched_left": unmatchedL, "unmatched_right": unmatchedR}, nil
}

// Process sorted left vertices. Each BFS finds a shortest augmenting path
// with sorted neighbor/enqueue order. Augmenting the next left prefix is
// sufficient to maintain a maximum matching for that prefix.
func bipartiteAugment(adjacent [][]int, rightCount int) ([]int, []int) {
	lm, rm := make([]int, len(adjacent)), make([]int, rightCount)
	for i := range lm {
		lm[i] = -1
	}
	for i := range rm {
		rm[i] = -1
	}
	previousLeft := make([]int, rightCount)
	leftSeen := make([]bool, len(adjacent))
	queue := make([]int, 0, len(adjacent))
	for root, neighbors := range adjacent {
		if len(neighbors) == 0 {
			continue
		}
		for j := range previousLeft {
			previousLeft[j] = -1
		}
		clear(leftSeen)
		queue = append(queue[:0], root)
		leftSeen[root] = true
		end := -1
		for head := 0; head < len(queue) && end < 0; head++ {
			i := queue[head]
			for _, j := range adjacent[i] {
				if j == lm[i] || previousLeft[j] >= 0 {
					continue
				}
				previousLeft[j] = i
				paired := rm[j]
				if paired < 0 {
					end = j
					break
				}
				if !leftSeen[paired] {
					leftSeen[paired] = true
					queue = append(queue, paired)
				}
			}
		}
		for end >= 0 {
			i := previousLeft[end]
			prior := lm[i]
			lm[i], rm[end] = end, i
			end = prior
		}
	}
	return lm, rm
}
