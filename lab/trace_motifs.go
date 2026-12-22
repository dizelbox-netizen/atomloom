package lab

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// TraceShape contains operation identities only. No recorded data or binding
// information is required or used.
type TraceShape struct {
	ID         string   `json:"case_id"`
	Family     string   `json:"family"`
	Operations []string `json:"operations"`
}

type MotifGoal struct {
	MinLength   int `json:"min_length"`
	MaxLength   int `json:"max_length"`
	MinTraces   int `json:"min_traces"`
	MinFamilies int `json:"min_families"`
	MaxResults  int `json:"max_results"`
}

// TraceMotif is a recurring contiguous shape, not an executable formula.
type TraceMotif struct {
	Operations []string `json:"operations"`
	Traces     int      `json:"traces"`
	Families   int      `json:"families"`
}

const (
	motifMaxTraces      = 128
	motifMaxSteps       = 128
	motifMaxLength      = 8
	motifMaxResults     = 64
	motifMaxWindowSlots = motifMaxTraces * motifMaxSteps * (motifMaxLength - 1)
)

// A nonzero compact ID indexes the validated operation table; unused tail
// positions stay zero. Maximum unique keys is traces × steps, below uint16.
type motifKey [motifMaxLength]uint16

type motifSupport struct {
	lastTrace   int
	traces      int
	families    [2]uint64
	familyCount int
	length      int
}

func motifLabelOK(s string) bool {
	return len(s) <= 256 && strings.TrimSpace(s) != "" && utf8.ValidString(s)
}

func motifGoalOK(g MotifGoal) bool {
	return g.MinLength >= 2 && g.MinLength <= g.MaxLength && g.MaxLength <= motifMaxLength &&
		g.MinTraces >= 2 && g.MinTraces <= motifMaxTraces &&
		g.MinFamilies >= 2 && g.MinFamilies <= motifMaxTraces &&
		g.MaxResults >= 1 && g.MaxResults <= motifMaxResults
}

// MineTraceMotifs enumerates bounded contiguous windows of validated pure
// operations. Each matching trace and family contributes at most one vote.
// It does not execute, compile, interpolate, or generalize any operation.
func MineTraceMotifs(ctx context.Context, s al.Snapshot, g MotifGoal, traces []TraceShape) ([]TraceMotif, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(traces) > motifMaxTraces {
		return nil, al.Reject(al.Limit)
	}
	if !motifGoalOK(g) || len(traces) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	seen := make(map[string]bool, len(traces))
	familyIDs := make(map[string]int, len(traces))
	operationIDs := map[string]uint16{}
	keys := []string{""}
	// Finish all validation before selecting any windows.
	families := make([]int, len(traces))
	encoded := make([][]uint16, len(traces))
	for i, trace := range traces {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(trace.ID) > 256 || len(trace.Family) > 256 || len(trace.Operations) > motifMaxSteps {
			return nil, al.Reject(al.Limit)
		}
		if !motifLabelOK(trace.ID) || !motifLabelOK(trace.Family) || seen[trace.ID] || len(trace.Operations) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		seen[trace.ID] = true
		family, ok := familyIDs[trace.Family]
		if !ok {
			family = len(familyIDs)
			familyIDs[trace.Family] = family
		}
		families[i] = family
		row := make([]uint16, len(trace.Operations))
		for j, key := range trace.Operations {
			if len(key) > 158 {
				return nil, al.Reject(al.Invalid)
			}
			id, ok := operationIDs[key]
			if !ok {
				if !al.ValidOperationKey(key) {
					return nil, al.Reject(al.Invalid)
				}
				spec, found := s.Lookup(key)
				if !found {
					return nil, al.Reject(al.Version)
				}
				if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
					return nil, al.Reject(al.Denied)
				}
				id = uint16(len(keys))
				keys = append(keys, key)
				operationIDs[key] = id
			}
			row[j] = id
		}
		encoded[i] = row
	}
	windows := map[motifKey]motifSupport{}
	slots := 0
	for i, row := range encoded {
		traceOrdinal := i + 1
		family := families[i]
		word, bit := family/64, uint64(1)<<uint(family%64)
		for start := range row {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			var key motifKey
			for j := 0; j < g.MaxLength && start+j < len(row); j++ {
				key[j] = row[start+j]
				length := j + 1
				if length < g.MinLength {
					continue
				}
				slots++
				if slots > motifMaxWindowSlots {
					return nil, al.Reject(al.Limit)
				}
				v := windows[key]
				if v.lastTrace == traceOrdinal {
					continue
				}
				v.lastTrace = traceOrdinal
				v.traces++
				v.length = length
				if v.families[word]&bit == 0 {
					v.families[word] |= bit
					v.familyCount++
				}
				windows[key] = v
			}
		}
	}
	type ranked struct {
		key                      motifKey
		traces, families, length int
	}
	eligible := make([]ranked, 0)
	for key, v := range windows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v.traces >= g.MinTraces && v.familyCount >= g.MinFamilies {
			eligible = append(eligible, ranked{key, v.traces, v.familyCount, v.length})
		}
	}
	slices.SortFunc(eligible, func(a, b ranked) int {
		if a.families != b.families {
			return b.families - a.families
		}
		if a.traces != b.traces {
			return b.traces - a.traces
		}
		if a.length != b.length {
			return b.length - a.length
		}
		for i := 0; i < a.length; i++ {
			if d := strings.Compare(keys[a.key[i]], keys[b.key[i]]); d != 0 {
				return d
			}
		}
		return 0
	})
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := make([]TraceMotif, 0, min(len(eligible), g.MaxResults))
	for _, v := range eligible[:cap(out)] {
		ops := make([]string, v.length)
		for i := range ops {
			ops[i] = keys[v.key[i]]
		}
		out = append(out, TraceMotif{Operations: ops, Traces: v.traces, Families: v.families})
	}
	return out, nil
}
