package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

// A port reads one typed receipt from an authenticated host. It has no access
// to the network or to a browser. The host checks the full capability request
// against the pinned plan and the current delivery before performing an effect.
// Simulation and skipped branches never open a request or consume a receipt.
type integrationPort struct {
	name    string
	inputs  al.Ports
	output  al.Kind
	skipped any
}

var integrationPorts = []integrationPort{
	{"messaging.check_post", al.Ports{"post": al.String}, al.Bool, false},
	{"browser.open", al.Ports{"url": al.String, "browser": al.String}, al.Bool, false},
	{"browser.find_button", al.Ports{"url": al.String, "selector": al.String, "labels": al.Array}, al.Object,
		al.Inputs{"button": "skipped", "sha": ""}},
	{"browser.click_once", al.Ports{"url": al.String, "target": al.Object}, al.String, "skipped"},
	{"gitlab.read_merge_request", al.Ports{"url": al.String}, al.Object,
		al.Inputs{"sha": "", "state": "", "draft": true, "viewer": "", "approvers": []string{}}},
	{"messaging.ensure_reaction", al.Ports{"post": al.String, "emoji": al.String}, al.Bool, false},
	{"inbox.archive", al.Ports{"item": al.String}, al.Bool, false},
}

func (p integrationPort) read(ctx context.Context, in al.Inputs, preview bool) (any, error) {
	if in["when"] != true {
		return p.skipped, nil
	}
	if preview {
		return in["example"], nil
	}
	s, _ := ctx.Value(sessionKey{}).(*session)
	if s == nil || s.step == "" {
		return nil, al.Reject(al.Denied)
	}
	if raw, ok := s.answers[s.step]; ok {
		if len(raw) > 64<<10 {
			return nil, al.Reject(al.Limit)
		}
		return al.Decode([]byte(raw))
	}
	args := al.Inputs{}
	for k := range p.inputs {
		args[k] = in[k]
	}
	s.question = al.Inputs{"op": p.name, "step": s.step, "args": args}
	return nil, al.Reject(al.Pending)
}

func registerIntegrations(r *al.Registry) {
	for _, p := range integrationPorts {
		ports := al.Ports{"when": al.Bool, "example": p.output}
		for k, t := range p.inputs {
			ports[k] = t
		}
		spec := al.Spec{Name: p.name, Version: "1.0.0", Inputs: ports, Output: p.output,
			Effect: al.Read, Capabilities: []string{p.name}}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return p.read(ctx, in, false)
		}}); err != nil {
			panic(err)
		}
	}
}
