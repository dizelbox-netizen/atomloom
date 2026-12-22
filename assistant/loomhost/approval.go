package main

import (
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// The Go process can only read a result from the private, per-run answer
// channel. Only the Python collector can turn a pending request into an
// external action. It supplies no user-controlled code, selectors or URLs.
type approvalStep struct {
	name    string
	ports   al.Ports
	output  al.Kind
	answers []string
}

var approvalSteps = []approvalStep{
	{"inspect_post", al.Ports{"channel": al.Bool, "sender": al.Bool, "repository": al.Bool, "event": al.Object}, al.Bool, []string{"verified"}},
	{"open_mr", al.Ports{"inspected": al.Bool, "url": al.String}, al.Bool, []string{"opened"}},
	{"find_approve", al.Ports{"opened": al.Bool}, al.String, []string{"ready", "existing"}},
	{"click_approve", al.Ports{"button": al.String}, al.String, []string{"approved", "existing"}},
	{"confirm_approval", al.Ports{"clicked": al.String}, al.Bool, []string{"confirmed"}},
	{"react_approved", al.Ports{"confirmed": al.Bool, "event": al.Object}, al.Bool, []string{"reacted"}},
	{"resolve_inbox", al.Ports{"reacted": al.Bool, "event": al.Object}, al.Array, []string{"resolved"}},
}

func (a approvalStep) op() string { return "assistant." + a.name }

func (a approvalStep) applicable(in al.Inputs) bool {
	switch a.name {
	case "inspect_post":
		return in["channel"] == true && in["sender"] == true && in["repository"] == true
	case "open_mr":
		return in["inspected"] == true && in["url"] != ""
	case "find_approve":
		return in["opened"] == true
	case "click_approve":
		return in["button"] == "ready" || in["button"] == "existing"
	case "confirm_approval":
		return in["clicked"] == "approved" || in["clicked"] == "existing"
	case "react_approved":
		return in["confirmed"] == true
	case "resolve_inbox":
		return in["reacted"] == true
	}
	return false
}

func (a approvalStep) evaluate(ctx context.Context, in al.Inputs, simulated bool) (any, error) {
	if !a.applicable(in) {
		switch a.output {
		case al.Array:
			return []string{}, nil
		case al.String:
			return "skipped", nil
		default:
			return false, nil
		}
	}
	answer := a.answers[0]
	if simulated && a.name == "click_approve" && in["button"] == "existing" {
		answer = "existing"
	}
	if !simulated {
		s, _ := ctx.Value(sessionKey{}).(*session)
		if s == nil || s.step == "" {
			return nil, al.Reject(al.Denied)
		}
		value, ok := s.answers[s.step]
		if !ok {
			s.question = al.Inputs{"op": a.op(), "step": s.step, "request": a.name}
			if a.name == "open_mr" {
				s.question["url"] = in["url"]
			}
			return nil, al.Reject(al.Pending)
		}
		if !slices.Contains(a.answers, value) {
			return nil, al.Reject(al.Invalid)
		}
		answer = value
	}
	if a.name == "click_approve" && in["button"] == "existing" && answer != "existing" {
		return nil, al.Reject(al.Invalid)
	}
	switch a.output {
	case al.String:
		return answer, nil
	case al.Array:
		return []string{"safari.approve", "chatzone.approved", "inbox.resolve"}, nil
	default:
		return true, nil
	}
}

func registerApprovalSteps(r *al.Registry) {
	for _, a := range approvalSteps {
		spec := al.Spec{Name: a.op(), Version: "1.0.0", Inputs: a.ports, Output: a.output,
			Effect: al.Read, Capabilities: []string{a.op()}}
		if err := r.Register(al.Func{Descriptor: spec,
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				return a.evaluate(ctx, in, false)
			}}); err != nil {
			panic(err)
		}
	}
}

func registerApprovalPolicy(readable map[string]bool) {
	for _, a := range approvalSteps {
		readable[a.op()] = true
	}
}

func registerApprovalSimulation(simulate map[string]func(context.Context, al.Inputs) (any, error)) {
	for _, a := range approvalSteps {
		simulate[a.op()+"@1.0.0"] = func(ctx context.Context, in al.Inputs) (any, error) {
			return a.evaluate(ctx, in, true)
		}
	}
}
