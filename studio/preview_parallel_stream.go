package studio

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"sync/atomic"

	al "github.com/dizelbox-netizen/atomloom"
)

const previewParallelTraceScope = "branches_v1"

type previewParallelTerminal struct {
	RunID     string `json:"run_id"`
	Events    int    `json:"events"`
	Complete  bool   `json:"complete"`
	Truncated bool   `json:"truncated"`
}

type previewParallelWireEvent struct {
	al.PreviewParallelTraceEvent
	RunID string `json:"run_id"`
}

type previewLogicalCompletion struct {
	id        string
	completed int
	total     int
}

// Only the writer goroutine touches ResponseWriter while the engine runs.
// Engine branches publish bounded events nonblocking; a slow client cannot
// hold a branch at an HTTP flush or change the meaning of its time interval.
type previewParallelWriter struct {
	stream        *previewStream
	runID         string
	events        chan al.PreviewParallelTraceEvent
	completions   chan previewLogicalCompletion
	done          chan struct{}
	once          sync.Once
	ordinaryLost  atomic.Bool
	forwarded     int
	parallelBytes int
	parallelLost  bool
}

func startPreviewParallelWriter(stream *previewStream, nodes []stepView) (*previewParallelWriter, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, al.Reject(al.Failed)
	}
	p := &previewParallelWriter{
		stream: stream, runID: hex.EncodeToString(nonce[:]),
		events:      make(chan al.PreviewParallelTraceEvent, al.PreviewParallelTraceMaxEvents),
		completions: make(chan previewLogicalCompletion, maxSteps),
		done:        make(chan struct{}),
	}
	go p.write(nodes)
	return p, nil
}

func (p *previewParallelWriter) completed(id string, n, total int) {
	// maxSteps top-level completions fit even if the writer has read none.
	select {
	case p.completions <- previewLogicalCompletion{id, n, total}:
	default:
		p.ordinaryLost.Store(true)
	}
}

func (p *previewParallelWriter) write(nodes []stepView) {
	defer close(p.done)
	begin, _ := json.Marshal(al.Inputs{"type": "parallel_trace_begin", "run_id": p.runID})
	p.stream.line(begin)
	completed := p.stream.observer(nodes)
	events, completions := p.events, p.completions
	for events != nil || completions != nil {
		select {
		case event, open := <-events:
			if !open {
				events = nil
				continue
			}
			if p.parallelLost {
				continue
			}
			raw, err := json.Marshal(previewParallelWireEvent{PreviewParallelTraceEvent: event, RunID: p.runID})
			if err != nil || p.parallelBytes+len(raw)+1 > al.PreviewParallelTraceMaxBytes {
				p.parallelLost = true
				continue
			}
			p.parallelBytes += len(raw) + 1
			p.stream.line(raw)
			if !p.stream.broken {
				p.forwarded++
			}
		case event, open := <-completions:
			if !open {
				completions = nil
				continue
			}
			completed(event.id, event.completed, event.total)
		}
	}
}

// Join the single writer before any terminal line or ordinary response use.
// Both producers have stopped when ExecutePreviewParallel returns.
func (p *previewParallelWriter) finish(summary al.PreviewParallelTraceSummary) {
	p.once.Do(func() {
		close(p.events)
		close(p.completions)
		<-p.done
		if p.ordinaryLost.Load() {
			p.stream.truncated = true
		}
		lost := summary.Truncated || p.parallelLost || p.forwarded != summary.Events
		p.stream.parallel = &previewParallelTerminal{
			RunID: p.runID, Events: p.forwarded,
			Complete:  summary.Complete && !lost && !p.stream.broken,
			Truncated: lost,
		}
	})
}
