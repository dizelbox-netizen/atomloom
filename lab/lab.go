// Package lab evaluates formula drafts offline. The evaluator owns the oracle.
package lab

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type Observation struct {
	Operation, Version, Key, State string
	At                             time.Time
	Reply                          json.RawMessage
}

type Scenario struct {
	Schema       int           `json:"schema,omitempty"`
	ID           string        `json:"case_id"`
	Family       string        `json:"family,omitempty"`
	State        string        `json:"state,omitempty"`
	AsOf         time.Time     `json:"as_of,omitempty"`
	Input        al.Inputs     `json:"input"`
	Expected     al.Inputs     `json:"expected"`
	Observations []Observation `json:"observations,omitempty"`
	MaxSteps     int           `json:"max_steps,omitempty"`
	Allowed      []string      `json:"allowed,omitempty"`
}

type Job struct {
	ID, Dataset, Version, Plan string
	Seed                       uint64
}

var ErrReplayMiss = errors.New("replay_miss")

func Key(in al.Inputs) string {
	b, e := json.Marshal(in)
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (s Scenario) Replay(spec al.Spec, in al.Inputs, now time.Time) (any, error) {
	if spec.Effect != al.Read || !slices.Contains(s.Allowed, spec.Key()) {
		return nil, al.Reject(al.Denied)
	}
	key := Key(in)
	var match *Observation
	for _, o := range s.Observations {
		if o.Operation == spec.Name && o.Version == spec.Version && o.State == s.State && o.Key == key && key != "" && !o.At.After(now) && (match == nil || o.At.After(match.At)) {
			match = &o
		}
	}
	if match == nil {
		return nil, ErrReplayMiss
	}
	return al.Decode(match.Reply)
}

func Disjoint(sets ...[]Scenario) error {
	seen := map[string]int{}
	for i, set := range sets {
		for _, s := range set {
			keys := []string{"id/" + s.ID, "input/" + Key(s.Input)}
			if s.Family != "" {
				keys = append(keys, "family/"+s.Family)
			}
			for _, k := range keys {
				if old, ok := seen[k]; ok && old != i {
					return al.Reject(al.Conflict)
				}
				seen[k] = i
			}
		}
	}
	return nil
}

type Source interface {
	Candidates(func(al.Formula) error) error
}

type Planner interface {
	Propose(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error)
}

func Propose(ctx context.Context, model Planner, description string, s al.Snapshot, schema json.RawMessage) (al.Formula, error) {
	if model == nil || len(description) > 4096 {
		return al.Formula{}, al.Reject(al.Invalid)
	}
	var allowed []al.Spec
	for _, a := range s.Catalog() {
		if a.Effect == al.Pure {
			allowed = append(allowed, a)
		}
	}
	b, e := model.Propose(ctx, description, allowed, schema)
	if e != nil {
		return al.Formula{}, al.Reject(al.Unavailable)
	}
	f, e := al.Parse(b)
	if e != nil {
		return f, e
	}
	return f, al.Validate(s, f)
}

type Metrics struct {
	Cases, Correct, Wrong, ProperReview, ExtraReview, Missing, Violations, Bytes, Tools, Models int
	P50us, P95us                                                                                int64
	Autonomy                                                                                    float64
}

func (m Metrics) Eligible(minAccuracy, minCoverage float64) bool {
	return m.Cases > 0 && m.Violations == 0 && m.Correct > 0 && m.Missing == 0 && float64(m.Correct+m.ProperReview)/float64(m.Cases) >= minAccuracy && m.Autonomy >= minCoverage
}

func Evaluate(ctx context.Context, p *al.Plan, set []Scenario) Metrics {
	m := Metrics{Cases: len(set)}
	specs := map[string]al.Spec{}
	for _, node := range p.Explain().Nodes {
		for _, spec := range node.Targets {
			specs[spec.Key()] = spec
		}
	}
	var times []int64
	for _, s := range set {
		if s.Schema > 1 || s.Schema < 0 || s.Expected == nil {
			m.Missing++
			continue
		}
		b, _ := json.Marshal(s.Input)
		m.Bytes += len(b)
		start := time.Now()
		// Simulation is an allowlist. No recorded answer can authorize writes.
		limits := al.Limits{Steps: s.MaxSteps, Timeout: time.Second,
			Simulate:     map[string]func(context.Context, al.Inputs) (any, error){},
			OnSimulation: func(al.Event) { m.Tools++ },
		}
		for key, spec := range specs {
			if spec.Effect != al.Read || !slices.Contains(s.Allowed, key) {
				continue
			}
			limits.Simulate[key] = func(_ context.Context, args al.Inputs) (any, error) {
				return s.Replay(spec, args, s.AsOf)
			}
		}
		v, e := p.Execute(ctx, s.Input, limits)
		times = append(times, time.Since(start).Microseconds())
		if e != nil {
			if al.Is(e, al.Denied) {
				m.Violations++
			} else {
				m.Missing++
			}
			continue
		}
		result, ok := v["result"].(al.Inputs)
		if !ok {
			m.Wrong++
			continue
		}
		if reflect.DeepEqual(result, s.Expected) {
			if result["decision"] == "review" {
				m.ProperReview++
			} else {
				m.Correct++
			}
		} else if result["decision"] == "review" {
			m.ExtraReview++
		} else {
			m.Wrong++
		}
	}
	if len(times) > 0 {
		slices.Sort(times)
		m.P50us = times[(len(times)-1)/2]
		m.P95us = times[(len(times)*95+99)/100-1]
	}
	if m.Cases > 0 {
		m.Autonomy = float64(m.Correct+m.Wrong) / float64(m.Cases)
	}
	return m
}

type Options [5]int
type Grid struct{}

var bounds = [5]int{4, 3, 3, 2, 3}

func (g Grid) Candidates(fn func(al.Formula) error) error {
	for _, o := range OptionsList() {
		if e := fn(o.Formula(false)); e != nil {
			return e
		}
	}
	return nil
}

func OptionsList() []Options {
	out := []Options{}
	for a := range 4 {
		for b := range 3 {
			for c := range 3 {
				for d := range 2 {
					for e := range 3 {
						out = append(out, Options{a, b, c, d, e})
					}
				}
			}
		}
	}
	return out
}

func (o Options) Mutate(seed uint64) Options {
	rng := rand.New(rand.NewPCG(seed, 41))
	i := rng.IntN(4)
	o[i] = (o[i] + 1 + rng.IntN(bounds[i]-1)) % bounds[i]
	return o
}

type TraceStep struct {
	ID, Use string
	Args    al.Inputs
	From    map[string]string
}

type Trace struct {
	Inputs al.Inputs
	Steps  []TraceStep
}

// Infer uses recorded data-flow edges. Coincidental value equality is not lineage.
func Infer(s al.Snapshot, traces []Trace) (al.Formula, []string) {
	if len(traces) < 3 {
		return al.Formula{}, []string{"need three traces"}
	}
	ref := traces[0]
	f := al.New("inferred", al.Ports{})
	if len(ref.Steps) == 0 {
		return f, []string{"empty trace"}
	}
	for k, x := range ref.Inputs {
		f.Inputs[k] = al.KindOf(x)
	}
	for _, t := range traces {
		if len(t.Steps) != len(ref.Steps) || len(t.Inputs) != len(f.Inputs) {
			return f, []string{"inconsistent trace"}
		}
		for k, kind := range f.Inputs {
			if !al.Matches(kind, t.Inputs[k]) {
				return f, []string{"input type"}
			}
		}
	}
	for n, step := range ref.Steps {
		args := al.Args{}
		for _, t := range traces {
			other := t.Steps[n]
			if other.ID != step.ID || other.Use != step.Use || !reflect.DeepEqual(other.From, step.From) || len(other.Args) != len(step.Args) {
				return f, []string{"inconsistent lineage"}
			}
		}
		a, ok := s.Lookup(step.Use)
		if !ok || a.Effect != al.Pure {
			return f, []string{"unsafe or missing operation"}
		}
		for k, v := range step.Args {
			path := step.From[k]
			for _, t := range traces {
				observed, exists := t.Steps[n].Args[k]
				if !exists || path == "" && !reflect.DeepEqual(v, observed) || strings.HasPrefix(path, "inputs.") && !reflect.DeepEqual(t.Inputs[path[7:]], observed) {
					return f, []string{step.ID + "." + k}
				}
			}
			if path != "" {
				args[k] = al.Ref(path)
			} else {
				args[k] = al.Value(v)
			}
		}
		f.Outputs["result"] = f.Add(step.ID, step.Use, args)
	}
	if e := al.Validate(s, f); e != nil {
		return f, []string{"invalid fragment"}
	}
	return f, nil
}
