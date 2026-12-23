package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	candidateAuditSideCap    = 512
	candidateAuditEdgeCap    = 8192
	candidateAuditIDCap      = 128
	candidateAuditWitnessCap = 64
)

func registerBipartiteCandidateAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_bipartite_candidates", Version: "1.0.0",
			Inputs: al.Ports{"left": al.Array, "right": al.Array, "edges": al.Records, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditBipartiteCandidates,
	})
}

func candidateAuditIDs(ctx context.Context, ids []any) (map[string]int, error) {
	ord := make(map[string]int, len(ids))
	for i, raw := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		id, ok := raw.(string)
		if !ok || id == "" || !utf8.ValidString(id) {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > candidateAuditIDCap {
			return nil, al.Reject(al.Limit)
		}
		if _, exists := ord[id]; exists {
			return nil, al.Reject(al.Invalid)
		}
		ord[id] = i
	}
	return ord, nil
}

func candidateAuditDegreeCounts(degrees []int) al.Inputs {
	var zero, one, many int64
	for _, degree := range degrees {
		switch degree {
		case 0:
			zero++
		case 1:
			one++
		default:
			many++
		}
	}
	return al.Inputs{"zero": zero, "one": one, "many": many}
}

func auditBipartiteCandidates(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	left, leftOK := in["left"].([]any)
	right, rightOK := in["right"].([]any)
	rows, rowsOK := in["edges"].([]any)
	limit, limitOK := in["witness_limit"].(int64)
	if len(in) != 4 || !leftOK || !rightOK || !rowsOK || !limitOK || limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(left) > candidateAuditSideCap || len(right) > candidateAuditSideCap ||
		len(rows) > candidateAuditEdgeCap || limit > candidateAuditWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	li, err := candidateAuditIDs(ctx, left)
	if err != nil {
		return nil, err
	}
	ri, err := candidateAuditIDs(ctx, right)
	if err != nil {
		return nil, err
	}
	ld, rd := make([]int, len(li)), make([]int, len(ri))
	edges := make([][2]int, 0, len(rows))
	seen := make(map[[2]int]struct{}, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, lok := row["left"].(string)
		r, rok := row["right"].(string)
		if !lok || !rok || l == "" || r == "" || !utf8.ValidString(l) || !utf8.ValidString(r) {
			return nil, al.Reject(al.Invalid)
		}
		if len(l) > candidateAuditIDCap || len(r) > candidateAuditIDCap {
			return nil, al.Reject(al.Limit)
		}
		i, iok := li[l]
		j, jok := ri[r]
		if !iok || !jok {
			return nil, al.Reject(al.Invalid)
		}
		edge := [2]int{i, j}
		if _, duplicate := seen[edge]; duplicate {
			return nil, al.Reject(al.Invalid)
		}
		seen[edge] = struct{}{}
		edges = append(edges, edge)
		ld[i]++
		rd[j]++
	}
	const reciprocal = "reciprocal_unique"
	const leftContested = "left_contested"
	const rightContested = "right_contested"
	const bothContested = "both_contested"
	counts := al.Inputs{"total": int64(len(edges)), reciprocal: int64(0), leftContested: int64(0),
		rightContested: int64(0), bothContested: int64(0)}
	witnesses := make([]any, 0, int(limit))
	var total int64
	for k, e := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, r := ld[e[0]] > 1, rd[e[1]] > 1
		status := reciprocal
		switch {
		case l && r:
			status = bothContested
		case l:
			status = leftContested
		case r:
			status = rightContested
		}
		counts[status] = counts[status].(int64) + 1
		if status != reciprocal {
			total++
			if len(witnesses) < int(limit) {
				witnesses = append(witnesses, al.Inputs{"status": status, "edge": int64(k + 1),
					"left": int64(e[0] + 1), "right": int64(e[1] + 1)})
			}
		}
	}
	leftCounts, rightCounts := candidateAuditDegreeCounts(ld), candidateAuditDegreeCounts(rd)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"left_degrees": leftCounts, "right_degrees": rightCounts, "edges": counts,
		"witness_total": total, "truncated": total > int64(len(witnesses)), "witnesses": witnesses}, nil
}
