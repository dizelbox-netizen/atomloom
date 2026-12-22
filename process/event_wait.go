package process

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/event"
)

const maxEventBytes = 256 << 10

// EventGate is trusted host state. It is not a client resume token.
type EventGate struct {
	Source string
	Type   string
	ID     string
	Digest string
	Input  json.RawMessage
}

// StartEventWait atomically arms a one-shot, pure run. The host must authenticate
// the event source before calling SignalEvent; an envelope is not credentials.
func (h Host) StartEventWait(id string, p *al.Plan, source, kind string, notBefore, deadline time.Time, budget int) (Run, error) {
	if h.DB == nil || !waitID(id) || p == nil || budget < 1 || budget > 16 ||
		len(source) > 256 || len(kind) > 128 || notBefore.IsZero() || !deadline.After(notBefore) || !deadline.After(h.now()) {
		return Run{}, al.Reject(al.Invalid)
	}
	tester := event.Envelope{SpecVersion: "1.0", ID: "config", Source: source, Type: kind, Time: notBefore.UTC().Format(time.RFC3339Nano), Data: al.Inputs{}}
	if _, err := tester.Object(); err != nil {
		return Run{}, err
	}
	if err := checkPurePlan(p); err != nil {
		return Run{}, err
	}
	r := Run{ID: id, Hash: p.Hash(), Status: Waiting, Total: 1, Remaining: budget, Due: notBefore.UTC(), Deadline: deadline.UTC(),
		Event: &EventGate{Source: source, Type: kind}}
	for _, n := range p.Explain().Nodes {
		r.Versions = append(r.Versions, n.Atom.Key())
	}
	err := h.DB.Update(func(s *al.State) error {
		if _, exists := s.Data["run/"+id]; exists {
			return al.Reject(al.Conflict)
		}
		return put(s, &r)
	})
	return r, err
}

func waitID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	return strings.IndexFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
	}) < 0
}

func checkPurePlan(p *al.Plan) error { return p.RequirePure() }

var eventReplay = errors.New("event already delivered")

// SignalEvent is the local trusted ingress. It checks the bound formula and
// typed input before atomically queuing the run. An exact accepted replay is
// a read-only no-op, even after the result is committed.
func (h Host) SignalEvent(id string, rev uint64, p *al.Plan, raw []byte) (r Run, accepted bool, err error) {
	if h.DB == nil || !waitID(id) || p == nil {
		return r, false, al.Reject(al.Invalid)
	}
	if len(raw) > maxEventBytes {
		return r, false, al.Reject(al.Limit)
	}
	if err = checkPurePlan(p); err != nil {
		return r, false, err
	}
	v, err := al.Decode(raw)
	if err != nil {
		return r, false, err
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return r, false, al.Reject(al.Invalid)
	}
	m, err := event.Parse(obj)
	if err != nil {
		return r, false, err
	}
	if !waitID(m.ID) {
		return r, false, al.Reject(al.Invalid)
	}
	if err = p.ValidateInputs(m.Data); err != nil {
		return r, false, err
	}
	input, err := json.Marshal(m.Data)
	if err != nil {
		return r, false, al.Reject(al.Invalid)
	}
	at, _ := time.Parse(time.RFC3339Nano, m.Time)
	m.Time = at.UTC().Format(time.RFC3339Nano)
	canonical, err := json.Marshal(m)
	if err != nil {
		return r, false, al.Reject(al.Invalid)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(canonical))
	err = h.DB.Update(func(s *al.State) error {
		var e error
		if r, e = read(*s, id); e != nil {
			return e
		}
		if p.Hash() != r.Hash {
			return al.Reject(al.Version)
		}
		if r.Event == nil || m.Type != r.Event.Type || m.Source != r.Event.Source {
			return al.Reject(al.Denied)
		}
		if r.Event.ID != "" {
			if r.Event.ID == m.ID && r.Event.Digest == digest {
				return eventReplay
			}
			return al.Reject(al.Conflict)
		}
		if r.Status != Waiting || r.Revision != rev {
			return al.Reject(al.Conflict)
		}
		now := h.now()
		if now.Before(r.Due) || !now.Before(r.Deadline) || at.Before(r.Due) || at.After(now) {
			return al.Reject(al.Conflict)
		}
		r.Event.ID, r.Event.Digest, r.Event.Input = m.ID, digest, input
		r.Status = Queued
		return put(s, &r)
	})
	if errors.Is(err, eventReplay) {
		return r, false, nil
	}
	return r, err == nil, err
}

func eventInput(r Run) (al.Inputs, string, error) {
	v, err := al.Decode(r.Event.Input)
	if err != nil {
		return nil, "", err
	}
	in, ok := v.(al.Inputs)
	if !ok || r.Event.ID == "" || r.Event.Digest == "" {
		return nil, "", al.Reject(al.Invalid)
	}
	return in, r.Event.ID, nil
}
