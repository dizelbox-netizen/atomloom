package std

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	stateTransitionMaxRows   = 4096
	stateTransitionMaxLabel  = 256
	stateTransitionMaxOutput = 1 << 20
)

type stateTransitionEvent struct {
	t     int64
	state string
}

type stateTransitionWindow struct {
	start, end int64
	initial    string
	events     []stateTransitionEvent
}

func registerStateTransitions(r *al.Registry) error {
	ports := al.Ports{"events": al.Records, "initial": al.String, "start": al.Int, "end": al.Int}
	if e := add(r, "state.segments", ports, al.Records, stateTransitionSegments); e != nil {
		return e
	}
	if e := add(r, "state.dwell_durations", ports, al.Records, stateTransitionDwell); e != nil {
		return e
	}
	return add(r, "state.transition_violations", al.Ports{"events": al.Records, "initial": al.String, "start": al.Int, "end": al.Int, "allowed": al.Records}, al.Records, stateTransitionViolations)
}

func stateTransitionLabel(s string) error {
	if len(s) > stateTransitionMaxLabel {
		return al.Reject(al.Limit)
	}
	if s == "" || !utf8.ValidString(s) {
		return al.Reject(al.Invalid)
	}
	return nil
}

func parseStateTransitionWindow(in al.Inputs) (stateTransitionWindow, error) {
	w := stateTransitionWindow{start: in["start"].(int64), end: in["end"].(int64), initial: in["initial"].(string)}
	raw := in["events"].([]any)
	if w.start >= w.end {
		return w, al.Reject(al.Invalid)
	}
	if e := stateTransitionLabel(w.initial); e != nil {
		return w, e
	}
	if len(raw) > stateTransitionMaxRows {
		return w, al.Reject(al.Limit)
	}
	w.events = make([]stateTransitionEvent, 0, len(raw))
	for _, value := range raw {
		row := value.(al.Inputs)
		t, tOK := row["time"].(int64)
		s, sOK := row["state"].(string)
		if len(row) != 2 || !tOK || !sOK {
			return w, al.Reject(al.Invalid)
		}
		if e := stateTransitionLabel(s); e != nil {
			return w, e
		}
		w.events = append(w.events, stateTransitionEvent{t: t, state: s})
	}
	slices.SortFunc(w.events, func(a, b stateTransitionEvent) int { return cmp.Compare(a.t, b.t) })
	for i := 1; i < len(w.events); i++ {
		if w.events[i-1].t == w.events[i].t {
			return w, al.Reject(al.Conflict)
		}
	}
	return w, nil
}

func (w stateTransitionWindow) walk(span func(int64, int64, string) error, change func(int64, string, string) error) error {
	start, current := w.start, w.initial
	for _, event := range w.events {
		if event.t < w.start {
			continue
		}
		if event.t >= w.end {
			break
		}
		if event.state == current {
			continue
		}
		if span != nil && event.t > start {
			if e := span(start, event.t, current); e != nil {
				return e
			}
		}
		if change != nil {
			if e := change(event.t, current, event.state); e != nil {
				return e
			}
		}
		start, current = event.t, event.state
	}
	if span != nil {
		return span(start, w.end, current)
	}
	return nil
}

type stateTransitionOutput struct {
	rows []any
	size int
}

func newStateTransitionOutput() stateTransitionOutput {
	return stateTransitionOutput{rows: make([]any, 0), size: 2}
}
func (out *stateTransitionOutput) add(row al.Inputs) error {
	raw, e := json.Marshal(row)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	out.size += len(raw)
	if len(out.rows) > 0 {
		out.size++
	}
	if out.size > stateTransitionMaxOutput {
		return al.Reject(al.Limit)
	}
	out.rows = append(out.rows, row)
	return nil
}

func stateTransitionSegments(in al.Inputs) (any, error) {
	window, e := parseStateTransitionWindow(in)
	if e != nil {
		return nil, e
	}
	out := newStateTransitionOutput()
	e = window.walk(func(a, b int64, s string) error {
		return out.add(al.Inputs{"start": a, "end": b, "state": s})
	}, nil)
	if e != nil {
		return nil, e
	}
	return out.rows, nil
}

func stateTransitionDwell(in al.Inputs) (any, error) {
	window, e := parseStateTransitionWindow(in)
	if e != nil {
		return nil, e
	}
	durations := make(map[string]uint64)
	order := make([]string, 0)
	e = window.walk(func(a, b int64, s string) error {
		current, exists := durations[s]
		if !exists {
			order = append(order, s)
		}
		delta := uint64(b) - uint64(a)
		if delta > math.MaxInt64-current {
			return al.Reject(al.Invalid)
		}
		durations[s] = current + delta
		return nil
	}, nil)
	if e != nil {
		return nil, e
	}
	out := newStateTransitionOutput()
	for _, s := range order {
		if e = out.add(al.Inputs{"state": s, "duration": int64(durations[s])}); e != nil {
			return nil, e
		}
	}
	return out.rows, nil
}

func stateTransitionViolations(in al.Inputs) (any, error) {
	window, e := parseStateTransitionWindow(in)
	if e != nil {
		return nil, e
	}
	raw := in["allowed"].([]any)
	if len(raw) > stateTransitionMaxRows {
		return nil, al.Reject(al.Limit)
	}
	edges := make(map[[2]string]bool, len(raw))
	for _, value := range raw {
		row := value.(al.Inputs)
		f, fOK := row["from"].(string)
		t, tOK := row["to"].(string)
		if len(row) != 2 || !fOK || !tOK || f == t {
			return nil, al.Reject(al.Invalid)
		}
		if e = stateTransitionLabel(f); e != nil {
			return nil, e
		}
		if e = stateTransitionLabel(t); e != nil {
			return nil, e
		}
		key := [2]string{f, t}
		if edges[key] {
			return nil, al.Reject(al.Conflict)
		}
		edges[key] = true
	}
	out := newStateTransitionOutput()
	e = window.walk(nil, func(t int64, from, to string) error {
		if edges[[2]string{from, to}] {
			return nil
		}
		return out.add(al.Inputs{"time": t, "from": from, "to": to})
	})
	if e != nil {
		return nil, e
	}
	return out.rows, nil
}
