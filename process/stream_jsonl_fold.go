package process

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"maps"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxJSONLFoldStateBytes = 64 << 10
	MaxJSONLFoldRecords    = 100_000
	maxJSONLFoldBytes      = 64 << 20
	maxJSONLFoldTime       = 30 * time.Second
)

// CheckPureJSONLFold verifies the exact pure reducer before any sample read.
func CheckPureJSONLFold(ctx context.Context, p *al.Plan, expectPlan string, maxRecords int) error {
	if ctx == nil || p == nil || maxRecords < 1 {
		return al.Reject(al.Invalid)
	}
	if maxRecords > MaxJSONLFoldRecords {
		return al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if expectPlan == "" || p.Hash() != expectPlan {
		return al.Reject(al.Conflict)
	}
	if !maps.Equal(p.Inputs(), al.Ports{"item": al.Object, "state": al.Object}) ||
		!maps.Equal(p.Outputs(), al.Ports{"state": al.Object}) {
		return al.Reject(al.Invalid)
	}
	if err := p.RequirePure(); err != nil {
		return al.Reject(al.CodeOf(err))
	}
	return nil
}

type JSONLFoldResult struct {
	Records int64     `json:"records"`
	State   al.Inputs `json:"state"`
}

// FoldPureJSONL returns only a detached final accumulator after a clean EOF.
// It never closes its reader and cannot interrupt a blocked caller Read.
// initial contains the exact JSON bytes of a single seed object.
func FoldPureJSONL(ctx context.Context, p *al.Plan, expectPlan string, in io.Reader, initial []byte, maxRecords int) (*JSONLFoldResult, error) {
	if in == nil {
		return nil, al.Reject(al.Invalid)
	}
	if err := CheckPureJSONLFold(ctx, p, expectPlan, maxRecords); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, maxJSONLFoldTime)
	defer cancel()
	if len(initial) > MaxJSONLFoldStateBytes {
		return nil, al.Reject(al.Limit)
	}
	seed, err := al.Decode(initial)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	state, ok := seed.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	checkState := func(next al.Inputs) error {
		raw, err := json.Marshal(next)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		if len(raw) > MaxJSONLFoldStateBytes {
			return al.Reject(al.Limit)
		}
		return nil
	}
	if err := checkState(state); err != nil {
		return nil, err
	}

	// Read at most budget+1 bytes even with bufio read-ahead, using the
	// extra byte solely to distinguish real EOF from over-cap input.
	reader := bufio.NewReaderSize(io.LimitReader(in, maxJSONLFoldBytes+1), MaxJSONLLineBytes+2)
	done, consumed := 0, 0
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, eof, present, wireBytes, err := readPureJSONLLine(ctx, reader, done == maxRecords)
		if err != nil {
			return nil, err
		}
		if !present {
			break
		}
		consumed += wireBytes
		if consumed > maxJSONLFoldBytes {
			return nil, al.Reject(al.Limit)
		}
		v, err := al.Decode(line)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		item, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out, err := p.Execute(ctx, al.Inputs{"item": item, "state": state}, al.Limits{Steps: 1024, Bytes: 1 << 20, Timeout: time.Second, Workers: 1})
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		next, ok := out["state"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Failed)
		}
		if err = checkState(next); err != nil {
			return nil, err
		}
		state = next
		done++
		if eof {
			break
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return &JSONLFoldResult{Records: int64(done), State: state}, nil
}
