package std

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sqlitePlanMaxRows   = 1024
	sqlitePlanMaxDetail = 2048
	sqlitePlanMaxDepth  = 64
	sqlitePlanMaxOutput = 1 << 20
)

func registerSQLiteQueryPlanProjection(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "sql.sqlite_query_plan_projection", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure,
		},
		Apply: sqliteQueryPlanProjection,
	})
}

type sqlitePlanNode struct {
	id, parent, auxiliary int64
	detail                string
}

// sqliteQueryPlanProjection accepts one bounded saved SQLite EQP row profile.
// It validates the supplied parent forest and labels literal detail prefixes,
// but executes no query and does not interpret the auxiliary value or costs.
func sqliteQueryPlanProjection(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > sqlitePlanMaxRows {
		return nil, al.Reject(al.Limit)
	}
	nodes := make([]sqlitePlanNode, 0, len(rows))
	index := make(map[int64]int, len(rows))
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := item.(al.Inputs)
		if !ok || len(row) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, a := row["id"].(int64)
		parent, b := row["parent"].(int64)
		aux, c := row["notused"].(int64)
		detail, d := row["detail"].(string)
		if !a || !b || !c || !d || id <= 0 || parent < 0 || detail == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(detail) > sqlitePlanMaxDetail {
			return nil, al.Reject(al.Limit)
		}
		if !utf8.ValidString(detail) || strings.ContainsRune(detail, 0) {
			return nil, al.Reject(al.Invalid)
		}
		if _, exists := index[id]; exists {
			return nil, al.Reject(al.Conflict)
		}
		index[id] = len(nodes)
		nodes = append(nodes, sqlitePlanNode{id, parent, aux, detail})
	}
	// Visit each node once in an iterative parent walk. The in-progress
	// marker detects self-edges and cycles, including a cycle without roots.
	// Compute depths from the root on unwind; input order is irrelevant.
	const (
		visiting uint8 = iota + 1
		done
	)
	status := make([]uint8, len(nodes))
	depths := make([]int64, len(nodes))
	chain := make([]int, 0, len(nodes))
	for i := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if status[i] == done {
			continue
		}
		chain = chain[:0]
		cur := i
		var depth int64 = -1
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if status[cur] == visiting {
				return nil, al.Reject(al.Conflict)
			}
			if status[cur] == done {
				depth = depths[cur]
				break
			}
			status[cur] = visiting
			chain = append(chain, cur)
			if nodes[cur].parent == 0 {
				break
			}
			parent, exists := index[nodes[cur].parent]
			if !exists {
				return nil, al.Reject(al.Invalid)
			}
			cur = parent
		}
		for j := len(chain) - 1; j >= 0; j-- {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			depth++
			if depth > sqlitePlanMaxDepth {
				return nil, al.Reject(al.Limit)
			}
			node := chain[j]
			depths[node] = depth
			status[node] = done
		}
	}

	out := make([]any, 0, len(nodes))
	size := 2
	for i, n := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{
			"id": n.id, "parent": n.parent, "notused": n.auxiliary,
			"detail": n.detail, "depth": depths[i], "kind": sqlitePlanKind(n.detail),
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(encoded)
		if len(out) > 0 {
			size++
		}
		if size > sqlitePlanMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

func sqlitePlanKind(detail string) string {
	switch {
	case strings.HasPrefix(detail, "SCAN "):
		return "scan"
	case strings.HasPrefix(detail, "SEARCH "):
		return "search"
	case strings.HasPrefix(detail, "USE TEMP B-TREE "):
		return "temp_btree"
	default:
		return "other"
	}
}
