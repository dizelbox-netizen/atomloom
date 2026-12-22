package webdata

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// ActionStageAccess is supplied out of band by the trusted host. Revision
// identifies the effective grant, principal and trust configuration, not a
// credential. Change it whenever those change. Never encode a bearer in it.
type ActionStageAccess struct {
	Revision string
	Driver   BrowserDriver `json:"-"`
	AllowGET bool
	Bearer   string    `json:"-"`
	Pool     *HTTPPool `json:"-"`
}

// ActionSequenceOptions belongs to the caller, never to the sequence file.
// Authorize checks a reviewed stage at admission and completion (step=""),
// and each concrete request immediately before dispatch (step=local step ID).
// Previously verified stages are reauthorized at each boundary (step="").
type ActionSequenceOptions struct {
	Scope     string
	Operation string
	Store     al.Store                                            `json:"-"`
	Access    map[string]ActionStageAccess                        `json:"-"`
	Authorize func(ctx context.Context, stage, step string) error `json:"-"`
}

type ActionStageResult struct {
	ID       string          `json:"id"`
	Profile  string          `json:"profile"`
	PlanHash string          `json:"plan_sha256"`
	Steps    []string        `json:"steps"`
	Delivery string          `json:"delivery,omitempty"`
	Recheck  bool            `json:"recheck,omitempty"`
	Outputs  al.Inputs       `json:"outputs"`
	Checks   map[string]bool `json:"checks,omitempty"`
}

// Verified is true only after all stages returned verified=true in this
// pass. On error, Stages contains the completed prefix, never a fabricated
// result for the failing stage. Delivery describes transport, not success.
type ActionSequenceResult struct {
	Mode      string              `json:"mode"`
	Scope     string              `json:"scope_sha256"`
	Stages    []ActionStageResult `json:"stages"`
	Verified  bool                `json:"verified"`
	StoppedAt string              `json:"stopped_at,omitempty"`
	// On error only. Omitted if the runner returned no transport evidence.
	InterruptedDelivery string `json:"interrupted_delivery,omitempty"`
}

type actionStageRun struct {
	browser BrowserOptions
	http    HTTPActionOptions
	pool    *HTTPPool
}

// ReplayActionSequence accepts a complete set of synthetic observations.
// It has no driver, network or persistent journal access. Invalid or missing
// replies are rejected even in stages an earlier predicate would skip.
func ReplayActionSequence(ctx context.Context, r *al.Registry, spec, replies []byte) (ActionSequenceResult, error) {
	var empty ActionSequenceResult
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	s, err := compileActionSequence(r, spec)
	if err != nil {
		return empty, err
	}
	raw, err := sequenceEnvelope(replies)
	if err != nil {
		return empty, err
	}
	rows, ok := raw.(al.Inputs)
	if !ok || len(rows) != len(s.stages) {
		return empty, al.Reject(al.Invalid)
	}
	runs := make([]actionStageRun, len(s.stages))
	for i, a := range s.stages {
		data, ok := rows[a.ID].(al.Inputs)
		if !ok {
			return empty, al.Reject(al.Invalid)
		}
		if a.Profile == "browser" {
			o, err := BrowserReplay(data)
			if err != nil {
				return empty, err
			}
			count := 0
			for _, e := range a.Actions {
				switch e.Atom {
				case buttonReady, textMatches:
					if _, ok := o.Replay[e.Step]; !ok {
						return empty, al.Reject(al.Invalid)
					}
					count++
				case getKey:
					if _, ok := o.HTTPReplay[e.Step]; !ok {
						return empty, al.Reject(al.Invalid)
					}
					count++
				}
			}
			if len(data) != count {
				return empty, al.Reject(al.Invalid)
			}
			runs[i].browser = o
			continue
		}
		if len(data) != len(a.Gets) {
			return empty, al.Reject(al.Invalid)
		}
		for _, g := range a.Gets {
			body, ok := data[g.Step].(string)
			if !ok {
				return empty, al.Reject(al.Invalid)
			}
			runs[i].http.Replay = append(runs[i].http.Replay, HTTPReply{Step: g.Step, Body: body})
		}
		if err := (HTTPSequenceOptions{Gets: a.Gets, Replay: runs[i].http.Replay}).validate(false); err != nil {
			return empty, err
		}
	}
	return s.run(ctx, runs, nil)
}

type sequenceGate func(context.Context, string, string) error

func (gate sequenceGate) check(ctx context.Context, stage, step string) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if gate != nil && gate(ctx, stage, step) != nil {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		return al.Reject(al.Denied)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}

// A stage grant can be revoked while a subsequent stage is in flight.
// Recheck the prerequisite grants as well as the one dispatching the call.
func (gate sequenceGate) requiring(prior []actionStage) sequenceGate {
	if gate == nil || len(prior) == 0 {
		return gate
	}
	return func(ctx context.Context, stage, step string) error {
		for _, dependency := range prior {
			if err := gate.check(ctx, dependency.ID, ""); err != nil {
				return err
			}
		}
		return gate.check(ctx, stage, step)
	}
}

// RunActionSequence reobserves preceding stages on recovery. A stable root
// operation pins the whole sequence and every access revision before the
// first read. Per-stage operation IDs preserve the existing guarded runners'
// durable no-second-write behavior even across a lost host response.
func RunActionSequence(ctx context.Context, r *al.Registry, spec []byte, o ActionSequenceOptions) (ActionSequenceResult, error) {
	var empty ActionSequenceResult
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	s, err := compileActionSequence(r, spec)
	if err != nil {
		return empty, err
	}
	if o.Scope != s.plan.Scope || o.Store == nil || !operationSyntax.MatchString(o.Operation) || o.Authorize == nil || len(o.Access) != len(s.stages) {
		return empty, al.Reject(al.Denied)
	}
	access := maps.Clone(o.Access)
	gate := sequenceGate(o.Authorize)
	runs := make([]actionStageRun, len(s.stages))
	revisions := make(map[string]string, len(runs))
	for i, a := range s.stages {
		grant, ok := access[a.ID]
		if !ok || !operationSyntax.MatchString(grant.Revision) || len(grant.Bearer) > MaxHTTPBearerBytes ||
			grant.Bearer != "" && !bearerSyntax.MatchString(grant.Bearer) {
			return empty, al.Reject(al.Denied)
		}
		revisions[a.ID] = grant.Revision
		key, _ := json.Marshal([]string{"action-stage/v1", o.Operation, a.ID})
		operation := actionHash(key)
		runs[i].pool = grant.Pool
		if grant.Pool != nil {
			if grant.Pool.state == nil {
				return empty, al.Reject(al.Denied)
			}
			grant.Pool.state.mu.Lock()
			closed := grant.Pool.state.closed
			grant.Pool.state.mu.Unlock()
			if closed {
				return empty, al.Reject(al.Denied)
			}
		}
		if a.Profile == "browser" {
			if grant.Driver == nil || a.reads > 0 && !grant.AllowGET ||
				grant.Bearer != "" && (a.reads == 0 || !strings.HasPrefix(a.Actions[0].URL, "https://")) {
				return empty, al.Reject(al.Denied)
			}
			runs[i].browser = BrowserOptions{
				Driver: grant.Driver, AllowGET: grant.AllowGET, Bearer: grant.Bearer,
				Store: o.Store, Operation: operation, Scope: a.BrowserScope,
			}
		} else {
			if grant.Driver != nil || grant.AllowGET {
				return empty, al.Reject(al.Denied)
			}
			runs[i].http = HTTPActionOptions{Store: o.Store, Operation: operation, Bearer: grant.Bearer}
		}
	}
	for _, a := range s.stages {
		if err := gate.check(ctx, a.ID, ""); err != nil {
			return empty, err
		}
	}
	// The root reservation contains digests only. In particular no bearer,
	// page content, response body or address is written to this record.
	pin, _ := json.Marshal([]any{"action-sequence/v1", o.Scope, revisions})
	key := "action-sequence/v1/" + actionHash([]byte(o.Operation))
	scope, _ := json.Marshal(actionHash(pin))
	err = o.Store.Update(func(state *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if state.Data == nil || state.Intents == nil {
			return al.Reject(al.Conflict)
		}
		if prior, ok := state.Data[key]; ok && !bytes.Equal(prior, scope) {
			return al.Reject(al.Conflict)
		}
		state.Data[key] = scope
		return nil
	})
	if err != nil {
		return empty, al.Reject(al.CodeOf(err))
	}
	return s.run(ctx, runs, gate)
}

func (s *actionSequence) run(ctx context.Context, runs []actionStageRun, gate sequenceGate) (ActionSequenceResult, error) {
	result := ActionSequenceResult{Scope: s.plan.Scope, Mode: "replay", Stages: []ActionStageResult{}}
	if gate != nil {
		result.Mode = "live"
	}
	verified := make(map[string]al.Inputs)
	for i, a := range s.stages {
		result.StoppedAt = a.ID
		current := gate.requiring(s.stages[:i])
		if err := current.check(ctx, a.ID, ""); err != nil {
			return result, err
		}
		input := maps.Clone(a.input)
		for port, b := range a.Bind {
			v, ok := verified[b.Stage][b.Output]
			got, err := json.Marshal(v)
			want, _ := json.Marshal(input[port])
			if !ok || err != nil || !bytes.Equal(got, want) {
				return result, al.Reject(al.Conflict)
			}
			input[port] = v
		}
		stage, err := a.run(ctx, s.registry.Fork(), input, runs[i], current)
		if err != nil {
			result.InterruptedDelivery = stage.Delivery
			return result, al.Reject(al.CodeOf(err))
		}
		if err := current.check(ctx, a.ID, ""); err != nil {
			result.InterruptedDelivery = stage.Delivery
			return result, err
		}
		if stage.PlanHash != a.Plan.Hash || len(stage.Steps) != len(a.Plan.Nodes) {
			return result, al.Reject(al.Conflict)
		}
		for j, n := range a.Plan.Nodes {
			if stage.Steps[j] != n.ID {
				return result, al.Reject(al.Conflict)
			}
		}
		ok, present := stage.Outputs["verified"].(bool)
		if !present {
			return result, al.Reject(al.Failed)
		}
		result.Stages = append(result.Stages, stage)
		if !ok {
			return result, nil
		}
		verified[a.ID] = stage.Outputs
	}
	result.Verified = true
	result.StoppedAt = ""
	return result, nil
}

func (a *actionStage) run(ctx context.Context, r *al.Registry, input al.Inputs, run actionStageRun, gate sequenceGate) (ActionStageResult, error) {
	out := ActionStageResult{ID: a.ID, Profile: a.Profile}
	if run.pool == nil {
		run.pool = NewHTTPPool(nil)
		defer run.pool.Close()
	}
	if a.Profile == "browser" {
		if gate != nil {
			run.browser.Authorize = func(ctx context.Context, b BrowserAction) error { return gate.check(ctx, a.ID, b.Step) }
		}
		b, err := run.pool.RunBrowser(ctx, r, a.document, input, run.browser)
		out.Recheck, out.Delivery = b.Recheck, b.Delivery
		if err != nil {
			return out, err
		}
		if b.Scope != a.BrowserScope || gate == nil && b.Mode != "replay" || gate != nil && b.Mode != "live" {
			return out, al.Reject(al.Conflict)
		}
		out.Steps, out.Outputs, out.PlanHash = b.Steps, b.Outputs, b.PlanHash
		out.Checks = b.Checks
		return out, nil
	}
	if gate != nil {
		ctx = WithHTTPAuthorization(ctx, func(ctx context.Context, step string) error { return gate.check(ctx, a.ID, step) })
	}
	opts := run.http
	opts.Gets = a.Gets
	var res HTTPResult
	var err error
	if a.Post != nil {
		opts.PlanHash, opts.Post = a.Plan.Hash, *a.Post
		reply, e := run.pool.RunHTTPAction(ctx, r, a.document, input, opts)
		res, err, out.Delivery = reply.HTTPResult, e, reply.Delivery
	} else {
		res, err = run.pool.RunHTTPSequence(ctx, r, a.document, input, HTTPSequenceOptions{Gets: a.Gets, Replay: opts.Replay, Bearer: opts.Bearer})
	}
	out.Steps, out.Outputs, out.PlanHash = res.Steps, res.Outputs, res.PlanHash
	return out, err
}
