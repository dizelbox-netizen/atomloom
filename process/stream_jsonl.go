package process

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxJSONLLineBytes  = 64 << 10
	MaxJSONLRecords    = 1_000_000
	maxJSONLFrameBytes = 1 << 20
)

// RunPureJSONL runs one isolated pure plan per JSON object line. A record
// frame is provisional until the stream has a complete frame and no error.
// This function does not own its I/O or preempt arbitrary blocking methods.
func RunPureJSONL(ctx context.Context, p *al.Plan, expectPlan string, in io.Reader, out io.Writer, maxRecords int) error {
	reject := func(code al.Code) error { return al.Reject(code) }
	if ctx == nil || p == nil || in == nil || out == nil || maxRecords < 1 {
		return reject(al.Invalid)
	}
	if maxRecords > MaxJSONLRecords {
		return reject(al.Limit)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	if expectPlan == "" || p.Hash() != expectPlan {
		return reject(al.Conflict)
	}
	if e := p.RequirePure(); e != nil {
		return reject(al.CodeOf(e))
	}
	reader := bufio.NewReaderSize(in, MaxJSONLLineBytes+2)
	emit := func(frame al.Inputs) error {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		b, e := json.Marshal(frame)
		if e != nil {
			return reject(al.Failed)
		}
		if len(b) >= maxJSONLFrameBytes {
			return reject(al.Limit)
		}
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		b = append(b, '\n')
		n, e := out.Write(b)
		if e != nil || n != len(b) {
			return reject(al.Unavailable)
		}
		return nil
	}
	done := 0
	for {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		line, eof, present, _, e := readPureJSONLLine(ctx, reader, done == maxRecords)
		if e != nil {
			return e
		}
		if !present {
			break
		}
		v, e := al.Decode(line)
		if e != nil {
			return reject(al.CodeOf(e))
		}
		object, ok := v.(al.Inputs)
		if !ok {
			return reject(al.Invalid)
		}
		result, e := p.Execute(ctx, object, al.Limits{Steps: 1024, Bytes: 1 << 20, Timeout: time.Second, Workers: 1})
		if e != nil {
			return reject(al.CodeOf(e))
		}
		if e = emit(al.Inputs{"type": "record", "index": int64(done), "outputs": result}); e != nil {
			return e
		}
		done++
		if eof {
			break
		}
	}
	return emit(al.Inputs{"type": "complete", "records": int64(done)})
}

func readPureJSONLLine(ctx context.Context, reader *bufio.Reader, exhausted bool) (line []byte, eof, present bool, wireBytes int, err error) {
	line, err = reader.ReadSlice('\n')
	if ctx.Err() != nil {
		return nil, false, false, 0, al.Reject(al.Canceled)
	}
	if err == bufio.ErrBufferFull {
		return nil, false, false, 0, al.Reject(al.Limit)
	}
	eof = err == io.EOF // Wrapped EOF means truncated input, never a successful completion.
	if err != nil && !eof {
		return nil, false, false, 0, al.Reject(al.Unavailable)
	}
	if eof && len(line) == 0 {
		return nil, true, false, 0, nil
	}
	wireBytes = len(line)
	if exhausted {
		return nil, false, false, 0, al.Reject(al.Limit)
	}
	if !eof {
		line = line[:len(line)-1]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
	}
	if len(line) > MaxJSONLLineBytes {
		return nil, false, false, 0, al.Reject(al.Limit)
	}
	if !utf8.Valid(line) || bytes.IndexByte(line, '\r') >= 0 {
		return nil, false, false, 0, al.Reject(al.Invalid)
	}
	return line, eof, true, wireBytes, nil
}
