package atomloom

import (
	"context"
	"encoding/json"
	"time"
)

type Decision string

const (
	Allow Decision = "allow"
	Ask   Decision = "ask"
	Deny  Decision = "deny"
)

type Identity struct{ Subject, Host, Run, Operation string }
type Terms struct {
	Resource, Recipient, Org, Currency, Revision string
	Minor                                        int64
}

type Request struct {
	Identity
	Terms
	Path, Plan, Atom, Arguments string
	Capabilities                []string
	Effect                      Effect
}

func (q Request) ID() string  { return digest(q) }
func (q Request) Key() string { return digest([]string{q.Host, q.Subject, q.Operation, q.Path}) }

type Policy func(context.Context, Request) Decision

func Intersect(ps ...Policy) Policy {
	return func(ctx context.Context, q Request) Decision {
		if len(ps) == 0 {
			return Deny
		}
		d := Allow
		for _, p := range ps {
			if p == nil {
				return Deny
			}
			switch p(ctx, q) {
			case Allow:
			case Ask:
				d = Ask
			default:
				return Deny
			}
		}
		return d
	}
}

type Rule struct {
	ID, Version, Subject, Host, Atom, Resource, Recipient, Org, Currency string
	Maximum                                                              int64
	Until                                                                time.Time
	Revoked                                                              bool
}

func (a Rule) Match(q Request, now time.Time) bool {
	return a.ID != "" && verRE.MatchString(a.Version) && !a.Revoked && now.Before(a.Until) && a.Subject == q.Subject && a.Host == q.Host && a.Atom == q.Atom && a.Resource != "" && a.Resource == q.Resource && a.Recipient == q.Recipient && a.Org == q.Org && a.Currency == q.Currency && q.Minor >= 0 && q.Minor <= a.Maximum
}

type Grant struct {
	Until time.Time
	Used  bool
}

type Intent struct {
	RequestID, Decision, Status string
	Result                      json.RawMessage
}

type Receipt struct {
	Value     any
	Confirmed bool
}

// Provider implements idempotent delivery and lookup by the same operation key.
type Provider interface {
	Apply(context.Context, string, Inputs) (Receipt, error)
	Lookup(context.Context, string) (Receipt, error)
}

type Event struct{ Action, RequestID, Key, State string }
type Guard struct {
	Identity  Identity
	Store     Store
	Policy    Policy
	Describe  func(Spec, Inputs) (Terms, error)
	Providers map[string]Provider
	// ParallelReadAtoms opts exact Read atom versions into concurrent
	// immediately allowed reads only. Describe, Policy, Notify and the
	// selected adapters must be safe for concurrent use. Writes and Ask
	// decisions still use the exclusive authorization path.
	ParallelReadAtoms map[string]bool
	Budget            map[string]int64
	Notify            func(Event)
}

func (g *Guard) emit(q Request, status string) {
	if g.Notify != nil {
		g.Notify(Event{q.Atom, q.ID(), q.Key(), status})
	}
}

// Approve must only be called by an authenticated owner endpoint.
func Approve(db Store, id string, until time.Time) error {
	if db == nil || len(id) != 64 {
		return Reject(Denied)
	}
	return db.Update(func(s *State) error {
		if _, present := s.Grants[id]; present {
			return Reject(Conflict)
		}
		if _, ok := s.Data["ask/"+id]; !ok {
			return Reject(Denied)
		}
		s.Grants[id] = Grant{Until: until}
		delete(s.Data, "ask/"+id)
		return nil
	})
}

func (r *execution) parallelRead(ctx context.Context, b binding, path string, in Inputs) (any, error, bool) {
	g := r.limits.Guard
	if g == nil || b.spec.Effect != Read || !g.ParallelReadAtoms[b.spec.Key()] || r.limits.Simulate != nil {
		return nil, nil, false
	}
	r.effects.RLock()
	defer r.effects.RUnlock()
	if ctx.Err() != nil {
		return nil, Reject(Canceled), true
	}
	if g.Policy == nil || g.Describe == nil || g.Identity.Host == "" || g.Identity.Subject == "" || g.Identity.Run == "" || g.Identity.Operation == "" {
		return nil, Reject(Denied), true
	}
	terms, e := g.Describe(b.spec.clone(), in)
	if e != nil || terms.Resource == "" || terms.Minor < 0 {
		return nil, Reject(Denied), true
	}
	q := Request{g.Identity, terms, path, r.hash, b.spec.Key(), digest(in), b.spec.Capabilities, b.spec.Effect}
	d := g.Policy(ctx, q)
	if d == Ask {
		return nil, nil, false
	}
	if d != Allow || g.Policy(ctx, q) != Allow || ctx.Err() != nil {
		return nil, Reject(Denied), true
	}
	g.emit(q, "allowed")
	value, e := invoke(ctx, b.atom, in)
	return value, e, true
}

func (r *execution) effect(ctx context.Context, b binding, path string, in Inputs) (any, error) {
	if v, e, handled := r.parallelRead(ctx, b, path, in); handled {
		return v, e
	}
	r.effects.Lock()
	defer r.effects.Unlock()
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	l := r.limits
	if l.Simulate != nil {
		fn, ok := l.Simulate[b.spec.Key()]
		if !ok || fn == nil || l.OnSimulation == nil {
			return nil, Reject(Denied)
		}
		l.OnSimulation(Event{Action: b.spec.Key(), State: "simulated"})
		return fn(ctx, in)
	}
	g := l.Guard
	if g == nil || g.Policy == nil || g.Describe == nil || g.Identity.Host == "" || g.Identity.Subject == "" || g.Identity.Run == "" || g.Identity.Operation == "" {
		return nil, Reject(Denied)
	}
	terms, e := g.Describe(b.spec.clone(), in)
	if e != nil || terms.Resource == "" || terms.Minor < 0 {
		return nil, Reject(Denied)
	}
	q := Request{g.Identity, terms, path, r.hash, b.spec.Key(), digest(in), b.spec.Capabilities, b.spec.Effect}
	d := g.Policy(ctx, q)
	if d != Allow && d != Ask {
		return nil, Reject(Denied)
	}
	id, k := q.ID(), q.Key()
	action := q.Effect == External || q.Effect == Write
	var provider Provider
	if action {
		provider = g.Providers[q.Atom]
		if provider == nil || g.Store == nil {
			return nil, Reject(Denied)
		}
	}
	if !action && d == Allow {
		if g.Policy(ctx, q) != Allow || ctx.Err() != nil {
			return nil, Reject(Denied)
		}
		g.emit(q, "allowed")
		return invoke(ctx, b.atom, in)
	}
	if g.Store == nil {
		return nil, Reject(Denied)
	}
	var waiting, known bool
	var prior Intent
	e = g.Store.Update(func(s *State) error {
		if action {
			if saved, ok := s.Intents[k]; ok {
				if saved.RequestID != id {
					return Reject(Conflict)
				}
				known = true
				prior = saved
				return nil
			}
		}
		if d == Ask {
			grant, ok := s.Grants[id]
			if !ok {
				waiting = true
				s.Data["ask/"+id] = json.RawMessage("true")
				return nil
			}
			if grant.Used || !l.Clock.Now().Before(grant.Until) {
				return Reject(Denied)
			}
			grant.Used = true
			s.Grants[id] = grant
		}
		if action {
			if q.Minor > 0 {
				cap, ok := g.Budget[q.Currency]
				if !ok || q.Currency == "" {
					return Reject(Denied)
				}
				bucket := digest([]string{q.Host, q.Subject, q.Currency})
				used := s.Spent[bucket]
				if cap < used || q.Minor > cap-used {
					return Reject(Denied)
				}
				s.Spent[bucket] += q.Minor
			}
			s.Intents[k] = Intent{RequestID: id, Decision: string(d), Status: "intent"}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if waiting {
		g.emit(q, "waiting")
		return nil, Reject(Pending)
	}
	if known && prior.Status == "confirmed" {
		return Decode(prior.Result)
	}
	if !known && d == Ask {
		valid := false
		e = g.Store.View(func(s State) error { valid = l.Clock.Now().Before(s.Grants[id].Until); return nil })
		if e != nil || !valid {
			return nil, Reject(Denied)
		}
	}
	if g.Policy(ctx, q) != d || ctx.Err() != nil {
		return nil, Reject(Denied)
	}
	if !action {
		return invoke(ctx, b.atom, in)
	}
	g.emit(q, "authorized")
	var rec Receipt
	if known {
		rec, e = safeProvider(func() (Receipt, error) { return provider.Lookup(ctx, k) })
	} else {
		rec, e = safeProvider(func() (Receipt, error) { return provider.Apply(ctx, k, in) })
	}
	outcome := "unknown"
	var raw []byte
	if e == nil {
		outcome = "accepted"
		if rec.Confirmed {
			v, _, err := copyValue(rec.Value)
			if err == nil && Matches(b.spec.Output, v) {
				outcome = "confirmed"
				raw, _ = json.Marshal(v)
			}
		}
	}
	e = g.Store.Update(func(s *State) error {
		old, ok := s.Intents[k]
		if !ok || old.RequestID != id {
			return Reject(Conflict)
		}
		if old.Status == "confirmed" {
			raw = old.Result
			outcome = "confirmed"
			return nil
		}
		old.Status = outcome
		old.Result = raw
		s.Intents[k] = old
		return nil
	})
	if e != nil {
		return nil, Reject(Unknown)
	}
	g.emit(q, outcome)
	if outcome != "confirmed" {
		return nil, Reject(Unknown)
	}
	return Decode(raw)
}

func safeProvider(fn func() (Receipt, error)) (rec Receipt, err error) {
	defer func() {
		if recover() != nil {
			err = Reject(Unknown)
		}
	}()
	return fn()
}
