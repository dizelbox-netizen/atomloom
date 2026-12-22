package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

const motifGoalBytes = 16 << 10
const motifTraceBytes = 512 << 10

func motifGoal(path string) (lab.MotifGoal, error) {
	var g lab.MotifGoal
	raw, e := readHubFile(path, motifGoalBytes)
	if e != nil {
		return g, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return g, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 5 {
		return g, al.Reject(al.Invalid)
	}
	for _, f := range []struct {
		key string
		to  *int
	}{
		{"min_length", &g.MinLength},
		{"max_length", &g.MaxLength},
		{"min_traces", &g.MinTraces},
		{"min_families", &g.MinFamilies},
		{"max_results", &g.MaxResults},
	} {
		n, ok := m[f.key].(int64)
		if !ok || n != int64(int(n)) {
			return lab.MotifGoal{}, al.Reject(al.Invalid)
		}
		*f.to = int(n)
	}
	return g, nil
}

func motifTraces(path string) ([]lab.TraceShape, error) {
	raw, e := readHubFile(path, motifTraceBytes)
	if e != nil {
		return nil, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]lab.TraceShape, 0, len(rows))
	for _, rawRow := range rows {
		row, ok := rawRow.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := row["case_id"].(string)
		family, familyOK := row["family"].(string)
		ops, opsOK := row["operations"].([]any)
		if !idOK || !familyOK || !opsOK {
			return nil, al.Reject(al.Invalid)
		}
		shape := lab.TraceShape{ID: id, Family: family, Operations: make([]string, 0, len(ops))}
		for _, v := range ops {
			op, ok := v.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			shape.Operations = append(shape.Operations, op)
		}
		out = append(out, shape)
	}
	return out, nil
}

func motifsCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 3 || args[0] != "mine-trace-motifs" {
		return nil, al.Reject(al.Invalid)
	}
	goal, e := motifGoal(args[1])
	if e != nil {
		return nil, e
	}
	traces, e := motifTraces(args[2])
	if e != nil {
		return nil, e
	}
	motifs, e := lab.MineTraceMotifs(ctx, s, goal, traces)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if motifs == nil {
		motifs = []lab.TraceMotif{}
	}
	return al.Inputs{"status": "suggestions_only", "motifs": motifs}, nil
}
