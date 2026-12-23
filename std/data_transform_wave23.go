package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerDataTransformWave23(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_nested_record_forest", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildNestedRecordForest},
		{Descriptor: al.Spec{Name: "records.flatten_nested_record_forest", Version: "1.0.0", Inputs: al.Ports{"forest": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: flattenNestedRecordForest},
		{Descriptor: al.Spec{Name: "records.materialize_record_tree_paths", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeRecordTreePaths},
		{Descriptor: al.Spec{Name: "records.aggregate_record_tree_subtotals_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "amount_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: aggregateRecordTreeSubtotals},
		{Descriptor: al.Spec{Name: "records.index_record_tree_preorder", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: indexRecordTreePreorder},
		{Descriptor: al.Spec{Name: "records.extract_record_tree_subforest", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "roots": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: extractRecordTreeSubforest},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave23Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

const wave23MaxDepth = 16

type wave23Node struct {
	id              string
	parent          any
	record          al.Inputs
	index           int
	children        []*wave23Node
	depth, pre, end int
}
type wave23Forest struct {
	nodes, roots, pre []*wave23Node
	index             map[string]*wave23Node
}

func wave23Read(ctx context.Context, raw any) (*wave23Forest, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	f := &wave23Forest{nodes: make([]*wave23Node, 0, len(rows)), index: map[string]*wave23Node{}}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave12Text(r["id"])
		if e != nil {
			return nil, e
		}
		parent, p := r["parent"]
		record, q := r["record"].(al.Inputs)
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		if parent != nil {
			if _, e := wave12Text(parent); e != nil {
				return nil, e
			}
			if parent == id {
				return nil, al.Reject(al.Conflict)
			}
		}
		if _, p := f.index[id]; p {
			return nil, al.Reject(al.Conflict)
		}
		n := &wave23Node{id: id, parent: parent, record: record, index: i}
		f.index[id] = n
		f.nodes = append(f.nodes, n)
	}
	for _, n := range f.nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if n.parent == nil {
			f.roots = append(f.roots, n)
		} else {
			p, ok := f.index[n.parent.(string)]
			if !ok {
				return nil, al.Reject(al.Conflict)
			}
			p.children = append(p.children, n)
		}
	}
	var visit func(*wave23Node, int) error
	visit = func(n *wave23Node, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth > wave23MaxDepth {
			return al.Reject(al.Limit)
		}
		n.depth = depth
		n.pre = len(f.pre)
		f.pre = append(f.pre, n)
		for _, c := range n.children {
			if e := visit(c, depth+1); e != nil {
				return e
			}
		}
		n.end = len(f.pre)
		return nil
	}
	for _, r := range f.roots {
		if e := visit(r, 0); e != nil {
			return nil, e
		}
	}
	if len(f.pre) != len(f.nodes) {
		return nil, al.Reject(al.Conflict)
	}
	return f, nil
}
func buildNestedRecordForest(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 1); e != nil {
		return nil, e
	}
	f, e := wave23Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	var nested func(*wave23Node) (any, error)
	nested = func(n *wave23Node) (any, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		children := make([]any, 0, len(n.children))
		for _, c := range n.children {
			x, e := nested(c)
			if e != nil {
				return nil, e
			}
			children = append(children, x)
		}
		return al.Inputs{"id": n.id, "ordinal": int64(n.index), "record": n.record, "children": children}, nil
	}
	out := make([]any, 0, len(f.roots))
	for _, r := range f.roots {
		x, e := nested(r)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return wave12Finish(ctx, out)
}
func flattenNestedRecordForest(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 1); e != nil {
		return nil, e
	}
	roots, e := wave12Rows(in["forest"])
	if e != nil {
		return nil, e
	}
	ids := map[string]bool{}
	ord := map[int64]al.Inputs{}
	var walk func([]any, any, int) error
	walk = func(rows []any, parent any, depth int) error {
		if len(rows) > 0 && depth > wave23MaxDepth {
			return al.Reject(al.Limit)
		}
		prev := int64(-1)
		for _, raw := range rows {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if len(ord) >= 4096 {
				return al.Reject(al.Limit)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 4 {
				return al.Reject(al.Invalid)
			}
			id, e := wave12Text(r["id"])
			if e != nil {
				return e
			}
			i, p := r["ordinal"].(int64)
			record, q := r["record"].(al.Inputs)
			children, z := r["children"].([]any)
			if !p || !q || !z || i < 0 || i >= 4096 || i <= prev {
				return al.Reject(al.Invalid)
			}
			prev = i
			if ids[id] || ord[i] != nil {
				return al.Reject(al.Conflict)
			}
			ids[id] = true
			ord[i] = al.Inputs{"id": id, "parent": parent, "record": record}
			if e := walk(children, id, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(roots, nil, 0); e != nil {
		return nil, e
	}
	out := make([]any, len(ord))
	for i := range out {
		r, p := ord[int64(i)]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = r
	}
	return wave12Finish(ctx, out)
}
func materializeRecordTreePaths(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 1); e != nil {
		return nil, e
	}
	f, e := wave23Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	out := make([]any, len(f.nodes))
	for _, n := range f.nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		path := make([]any, n.depth+1)
		p := n
		for i := n.depth; i >= 0; i-- {
			path[i] = p.id
			if p.parent != nil {
				p = f.index[p.parent.(string)]
			}
		}
		out[n.index] = al.Inputs{"ordinal": int64(n.index), "id": n.id, "depth": int64(n.depth), "path": path}
	}
	return wave12Finish(ctx, out)
}
func aggregateRecordTreeSubtotals(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 2); e != nil {
		return nil, e
	}
	f, e := wave23Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["amount_field"])
	if e != nil {
		return nil, e
	}
	totals := make([]*big.Int, len(f.nodes))
	out := make([]any, len(f.nodes))
	for i := len(f.pre) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := f.pre[i]
		v, ok := n.record[field].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		sum := big.NewInt(v)
		for _, c := range n.children {
			sum.Add(sum, totals[c.index])
		}
		totals[n.index] = sum
		out[n.index] = al.Inputs{"ordinal": int64(n.index), "id": n.id, "subtotal": sum.String(), "node_count": int64(n.end - n.pre)}
	}
	return wave12Finish(ctx, out)
}
func indexRecordTreePreorder(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 1); e != nil {
		return nil, e
	}
	f, e := wave23Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	out := make([]any, len(f.nodes))
	for _, n := range f.nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out[n.index] = al.Inputs{"ordinal": int64(n.index), "id": n.id, "depth": int64(n.depth), "preorder": int64(n.pre), "subtree_end": int64(n.end)}
	}
	return wave12Finish(ctx, out)
}
func extractRecordTreeSubforest(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave23Start(ctx, in, 2); e != nil {
		return nil, e
	}
	f, e := wave23Read(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	roots, ok := in["roots"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(roots) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	selected := make([]bool, len(f.nodes))
	detached := map[string]bool{}
	for _, raw := range roots {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		id, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		n, p := f.index[id]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		if detached[id] {
			return nil, al.Reject(al.Conflict)
		}
		detached[id] = true
		for _, x := range f.pre[n.pre:n.end] {
			if selected[x.index] {
				return nil, al.Reject(al.Conflict)
			}
			selected[x.index] = true
		}
	}
	out := make([]any, 0)
	for _, n := range f.nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !selected[n.index] {
			continue
		}
		parent := n.parent
		if detached[n.id] {
			parent = nil
		}
		out = append(out, al.Inputs{"id": n.id, "parent": parent, "record": n.record})
	}
	return wave12Finish(ctx, out)
}
