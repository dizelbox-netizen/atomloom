package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const partitionIsolationOp = "quality.audit_partition_isolation@1.0.0"

type isolationOracleRow struct {
	split int
	tags  []string
}

func isolationInput(rows []isolationOracleRow, limit int64) al.Inputs {
	raw := make([]any, len(rows))
	names := []string{"train", "holdout", "third"}
	for i, row := range rows {
		ids := make([]any, len(row.tags))
		for j, tag := range row.tags {
			ids[j] = al.Inputs{"namespace": tag[:1], "key": tag[1:]}
		}
		raw[i] = al.Inputs{"partition": names[row.split], "identities": ids}
	}
	return al.Inputs{"partitions": []any{"train", "holdout", "third"}, "rows": raw, "witness_limit": limit}
}

// Independent bounded oracle: construct pairwise row adjacency by exact tag
// equality and enumerate reachable rows by BFS. It never uses DSU, a token
// owner map, a canonical representative, or production report code.
func partitionIsolationBFS(rows []isolationOracleRow, limit int64) al.Inputs {
	adj := make([][]int, len(rows))
	var counts, touched [3]int64
	for i, a := range rows {
		counts[a.split]++
		for j, b := range rows[:i] {
			edge := false
			for _, ta := range a.tags {
				for _, tb := range b.tags {
					edge = edge || ta == tb
				}
			}
			if edge {
				adj[i] = append(adj[i], j)
				adj[j] = append(adj[j], i)
			}
		}
	}
	visited := make([]bool, len(rows))
	witnesses := []any{}
	var components, spanning, affected int64
	for i := range rows {
		if visited[i] {
			continue
		}
		visited[i] = true
		pending := []int{i}
		components++
		var first, bySplit [3]int64
		for len(pending) > 0 {
			k := pending[0]
			pending = pending[1:]
			slot, ordinal := rows[k].split, int64(k+1)
			bySplit[slot]++
			if first[slot] == 0 || ordinal < first[slot] {
				first[slot] = ordinal
			}
			for _, next := range adj[k] {
				if !visited[next] {
					visited[next] = true
					pending = append(pending, next)
				}
			}
		}
		members := []any{}
		for j, ordinal := range first {
			if ordinal != 0 {
				members = append(members, al.Inputs{"partition": int64(j + 1), "first_row": ordinal})
			}
		}
		if len(members) < 2 {
			continue
		}
		spanning++
		for j, n := range bySplit {
			touched[j] += n
			affected += n
		}
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"first_row": int64(i + 1), "partitions": members})
		}
	}
	partitions := []any{}
	for j, n := range counts {
		partitions = append(partitions, al.Inputs{"partition": int64(j + 1), "rows": n, "affected_rows": touched[j]})
	}
	return al.Inputs{"rows": int64(len(rows)), "components": components, "spanning_components": spanning,
		"affected_rows": affected, "partitions": partitions, "witnesses": witnesses, "truncated": spanning > int64(len(witnesses))}
}

func TestPartitionIsolationExhaustiveTiny(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	choices := []isolationOracleRow{
		{0, []string{"ax"}}, {0, []string{"ax", "ay"}}, {1, []string{"ay"}},
		{1, []string{"bx"}}, {2, []string{"ay", "bx"}}, {2, []string{"ax"}},
	}
	var exercise func([]isolationOracleRow)
	exercise = func(rows []isolationOracleRow) {
		for _, limit := range []int64{0, 1, 16} {
			got, err := c.Invoke(context.Background(), partitionIsolationOp, isolationInput(rows, limit), al.Limits{})
			if want := partitionIsolationBFS(rows, limit); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("synthetic rows %v, cap %d, error %v, got %#v, want %#v", rows, limit, err, got, want)
			}
		}
		if len(rows) < 4 {
			for _, x := range choices {
				exercise(append(rows, x))
			}
		}
	}
	exercise(nil)

	// Rows 1--3 span by a same-partition alias bridge. Row 4 spells
	// the same key in another namespace and must stay isolated.
	rows := []isolationOracleRow{choices[0], choices[1], choices[2], choices[3]}
	got, err := c.Invoke(context.Background(), partitionIsolationOp, isolationInput(rows, 1), al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r := got.(al.Inputs)
	want := []any{al.Inputs{"first_row": int64(1), "partitions": []any{
		al.Inputs{"partition": int64(1), "first_row": int64(1)}, al.Inputs{"partition": int64(2), "first_row": int64(3)},
	}}}
	if r["affected_rows"] != int64(3) || r["components"] != int64(2) || !reflect.DeepEqual(r["witnesses"], want) {
		t.Fatal(r)
	}
}

func TestPartitionIsolationLimitsAndInvalid(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(ctx context.Context, in al.Inputs) (any, error) {
		return c.Invoke(ctx, partitionIsolationOp, in, al.Limits{})
	}
	rows := make([]isolationOracleRow, partitionIsolationRowCap)
	for i := range rows {
		rows[i] = isolationOracleRow{i % 2, []string{"aprivate"}}
	}
	in := isolationInput(rows, 0)
	got, err := invoke(context.Background(), in)
	if err != nil || got.(al.Inputs)["affected_rows"] != int64(partitionIsolationRowCap) ||
		got.(al.Inputs)["truncated"] != true {
		t.Fatal(got, err)
	}
	badRow := func(p any, ids ...any) al.Inputs {
		return al.Inputs{"partition": p, "identities": ids}
	}
	id := al.Inputs{"namespace": "private", "key": "same"}
	var oversize [129]byte
	for i := range oversize {
		oversize[i] = 'x'
	}
	negatives := []struct {
		name string
		edit func(al.Inputs)
		code al.Code
	}{
		{"negative limit before cardinality", func(x al.Inputs) {
			x["witness_limit"], x["partitions"] = int64(-1), make([]any, 9)
		}, al.Invalid},
		{"too few partitions", func(x al.Inputs) { x["partitions"] = []any{"train"} }, al.Invalid},
		{"outer cap before nested error", func(x al.Inputs) {
			x["rows"] = append(x["rows"].([]any), badRow("unknown", id))
		}, al.Limit},
		{"witness cap", func(x al.Inputs) { x["witness_limit"] = int64(17) }, al.Limit},
		{"duplicate labels", func(x al.Inputs) { x["partitions"] = []any{"train", "train", "holdout"} }, al.Invalid},
		{"late unknown partition", func(x al.Inputs) { x["rows"].([]any)[len(rows)-1] = badRow("unknown", id) }, al.Invalid},
		{"identity duplicate", func(x al.Inputs) { x["rows"].([]any)[0] = badRow("train", id, id) }, al.Invalid},
		{"empty identities", func(x al.Inputs) { x["rows"].([]any)[0] = badRow("train", []any{}...) }, al.Invalid},
		{"identity cap before duplicates", func(x al.Inputs) { x["rows"].([]any)[0] = badRow("train", id, id, id, id, id) }, al.Limit},
		{"wrong nested type", func(x al.Inputs) { x["rows"].([]any)[0] = badRow("train", nil) }, al.Invalid},
		{"extra field", func(x al.Inputs) { x["rows"].([]any)[0].(al.Inputs)["extra"] = "private" }, al.Invalid},
		{"nul identity", func(x al.Inputs) {
			x["rows"].([]any)[0] = badRow("train", al.Inputs{"namespace": "private", "key": "a\x00"})
		}, al.Invalid},
		{"asciionly", func(x al.Inputs) {
			x["rows"].([]any)[0] = badRow("train", al.Inputs{"namespace": "private", "key": "a\u00e9"})
		}, al.Invalid},
		{"key byte cap", func(x al.Inputs) {
			x["rows"].([]any)[0] = badRow("train", al.Inputs{"namespace": "private", "key": string(oversize[:])})
		}, al.Limit},
	}
	for _, tc := range negatives {
		t.Run(tc.name, func(t *testing.T) {
			in := isolationInput(rows, 0)
			tc.edit(in)
			out, err := invoke(context.Background(), in)
			if out != nil || !al.Is(err, tc.code) {
				t.Fatalf("expected %s and no output, got %#v %v", tc.code, out, err)
			}
		})
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if out, err := auditPartitionIsolation(ctx, isolationInput(rows, 0)); out != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled: %#v %v", out, err)
	}
}
