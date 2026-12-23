package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

// Bound metadata independently from the normal preview result. Dropping any
// completion must be declared; the terminal output is otherwise unchanged.
const previewStreamMetadataMax = 32 << 10

type previewStream struct {
	w         http.ResponseWriter
	flush     *http.ResponseController
	cancel    context.CancelFunc
	bytes     int
	count     int
	truncated bool
	broken    bool
	parallel  *previewParallelTerminal
}

func startPreviewStream(w http.ResponseWriter, cancel context.CancelFunc) *previewStream {
	if _, flushable := w.(http.Flusher); !flushable {
		return nil
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	return &previewStream{w: w, flush: http.NewResponseController(w), cancel: cancel}
}

func (s *previewStream) line(raw []byte) {
	if s.broken {
		return
	}
	if _, err := s.w.Write(append(raw, '\n')); err != nil {
		s.broken = true
		s.cancel()
		return
	}
	if err := s.flush.Flush(); err != nil {
		s.broken = true
		s.cancel()
	}
}

func (s *previewStream) observer(nodes []stepView) func(string, int, int) {
	kinds := make(map[string]al.Kind, len(nodes))
	for _, step := range nodes {
		kinds[step.ID] = step.Output
	}
	return func(id string, _, _ int) {
		if s.broken || s.truncated {
			return
		}
		kind, ok := kinds[id]
		if !ok || s.count >= len(nodes) || s.count >= maxSteps {
			s.truncated = true
			return
		}
		line, err := json.Marshal(al.Inputs{"type": "completed", "id": id, "output_kind": kind, "state": "completed"})
		if err != nil || s.bytes+len(line)+1 > previewStreamMetadataMax {
			s.truncated = true
			return
		}
		s.bytes += len(line) + 1
		s.count++
		s.line(line)
	}
}

func (s *previewStream) fail(code al.Code) {
	s.failDetail(code, "")
}

func (s *previewStream) failDetail(code al.Code, diagnostic string) {
	m := al.Inputs{"type": "error", "code": code, "truncated": s.truncated}
	if s.parallel != nil {
		m["parallel_trace"] = s.parallel
	}
	if diagnostic != "" {
		m["diagnostic"] = diagnostic
	}
	raw, _ := json.Marshal(m)
	s.line(raw)
}

func (s *previewStream) finish(reply al.Inputs) {
	result, err := json.Marshal(reply)
	if err != nil {
		s.fail(al.Failed)
		return
	}
	if len(result) > maxResponse {
		s.fail(al.Limit)
		return
	}
	var line bytes.Buffer
	line.Grow(len(result) + 50)
	line.WriteString(`{"type":"result","truncated":`)
	if s.truncated {
		line.WriteString("true")
	} else {
		line.WriteString("false")
	}
	if s.parallel != nil {
		raw, _ := json.Marshal(s.parallel)
		line.WriteString(`,"parallel_trace":`)
		line.Write(raw)
	}
	line.WriteString(`,"result":`)
	line.Write(result)
	line.WriteByte('}')
	s.line(line.Bytes())
}
