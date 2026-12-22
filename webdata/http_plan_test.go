package webdata

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestPlanHTTPSequenceMatchesReplay(t *testing.T) {
	input, opts := sequenceFixture("https://example.invalid")
	source := []byte(sequenceFormula)
	p, err := PlanHTTPSequence(sequenceRegistry(t), source, input, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.InputsChecked || !maps.Equal(p.Inputs, al.Ports{"item": al.String, "base": al.String}) ||
		!maps.Equal(p.Outputs, al.Ports{"before": al.String, "after": al.String, "same": al.Bool}) ||
		!slices.Equal(p.Requests, []HTTPRequestStep{{"before_read", "GET", false}, {"after_read", "GET", true}}) {
		t.Fatal(p)
	}
	opts.Replay = []HTTPReply{{"before_read", "first"}, {"after_read", "second"}}
	replay, err := RunHTTPSequence(t.Context(), sequenceRegistry(t), source, input, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkHTTPPreview(t, p, replay)
}

func checkHTTPPreview(t *testing.T, p HTTPPlan, replay HTTPResult) {
	t.Helper()
	if p.PlanHash == "" || p.Plan.Hash != p.PlanHash || replay.PlanHash != p.PlanHash ||
		!slices.Equal(p.Steps, replay.Steps) || len(p.Plan.Nodes) != len(p.Steps) ||
		!maps.Equal(p.Plan.Outputs, p.Outputs) {
		t.Fatal(p, replay)
	}
	for i, n := range p.Plan.Nodes {
		if n.ID != p.Steps[i] {
			t.Fatal(n.ID, p.Steps)
		}
	}
}

func TestPlanHTTPActionMatchesReplay(t *testing.T) {
	input, opts := actionExample("https://example.invalid")
	runtime := opts
	opts.Replay = nil
	source := []byte(actionDoc)
	p, err := PlanHTTPAction(std.Registry(), source, input, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.InputsChecked || p.Outputs["verified"] != al.Bool || p.Inputs["action"] != al.String ||
		!slices.Equal(p.Requests, []HTTPRequestStep{{"before", "GET", false}, {"commit", "POST", true}, {"after", "GET", false}}) {
		t.Fatal(p)
	}
	runtime.PlanHash = p.PlanHash
	replay, err := RunHTTPAction(t.Context(), std.Registry(), source, input, runtime)
	if err != nil {
		t.Fatal(err)
	}
	checkHTTPPreview(t, p, replay.HTTPResult)
	opts.PlanHash = p.PlanHash
	if _, err := PlanHTTPAction(std.Registry(), source, nil, opts); err != nil {
		t.Fatal(err)
	}
	opts.PlanHash = "stale"
	if _, err := PlanHTTPAction(std.Registry(), source, nil, opts); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
}

func TestPlanHTTPInputChecks(t *testing.T) {
	_, seq := sequenceFixture("https://example.invalid")
	_, action := actionExample("https://example.invalid")
	action.Replay = nil
	for name, plan := range map[string]func(al.Inputs) (HTTPPlan, error){
		"sequence": func(in al.Inputs) (HTTPPlan, error) {
			return PlanHTTPSequence(sequenceRegistry(t), []byte(sequenceFormula), in, seq)
		},
		"action": func(in al.Inputs) (HTTPPlan, error) {
			return PlanHTTPAction(std.Registry(), []byte(actionDoc), in, action)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := plan(nil)
			if err != nil || p.InputsChecked || len(p.Inputs) == 0 {
				t.Fatal(p, err)
			}
			wrong := al.Inputs{}
			for k := range p.Inputs {
				wrong[k] = true
			}
			for _, in := range []al.Inputs{{}, wrong} {
				if got, err := plan(in); !al.Is(err, al.Invalid) || got.PlanHash != "" {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func TestPlanHTTPNoEvaluation(t *testing.T) {
	r := std.Registry()
	called := false
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "test.probe", Version: "1.0.0", Inputs: al.Ports{"a": al.Bool}, Output: al.Bool, Effect: al.Pure},
		Apply:      func(context.Context, al.Inputs) (any, error) { called = true; return nil, al.Reject(al.Failed) },
	})
	if err != nil {
		t.Fatal(err)
	}
	const url = "https://example.invalid/test"
	doc := strings.Replace(assertedHTTP, "logic.not@", "test.probe@", 1)
	p, err := PlanHTTPSequence(r, []byte(doc), al.Inputs{"target": url, "blocked": true}, HTTPSequenceOptions{Gets: []HTTPGet{{"fetch", url}}})
	if err != nil || called || !slices.Equal(p.Steps, []string{"ready", "fetch", "clean"}) || !p.Requests[0].Conditional {
		t.Fatal(p, err, called)
	}
	input, opts := actionExample("https://example.invalid")
	opts.Replay = nil
	opts.Operation = "private-operation"
	opts.Post.Body["next"] = "private-body"
	input["target"] = "private-input"
	p, err = PlanHTTPAction(std.Registry(), []byte(actionDoc), input, opts)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), "example.invalid") || strings.Contains(string(raw), "private-") {
		t.Fatal(string(raw), err)
	}
	var wire map[string]json.RawMessage
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"inputs_checked", "inputs", "outputs", "steps", "requests", "plan", "plan_sha256"} {
		if wire[k] == nil {
			t.Fatal(k)
		}
	}
}

func TestPlanHTTPRejectsInvalidPermissions(t *testing.T) {
	for _, edit := range []func(*HTTPSequenceOptions){
		func(o *HTTPSequenceOptions) { o.Gets = nil },
		func(o *HTTPSequenceOptions) { slices.Reverse(o.Gets) },
		func(o *HTTPSequenceOptions) { o.Gets[1].URL = "https://other.invalid/" },
		func(o *HTTPSequenceOptions) { o.Bearer = "synthetic" },
		func(o *HTTPSequenceOptions) { o.Replay = []HTTPReply{{"before_read", "ok"}, {"after_read", "ok"}} },
	} {
		input, opts := sequenceFixture("https://example.invalid")
		edit(&opts)
		if p, err := PlanHTTPSequence(sequenceRegistry(t), []byte(sequenceFormula), input, opts); err == nil || p.PlanHash != "" {
			t.Fatal(p, err)
		}
	}
	for _, edit := range []func(*HTTPActionOptions){
		func(o *HTTPActionOptions) { o.Post.Body = nil },
		func(o *HTTPActionOptions) { o.Post.Body = al.Inputs{"bad": make(chan int)} },
		func(o *HTTPActionOptions) { o.Post.Step = "unrelated" },
		func(o *HTTPActionOptions) { o.Post.URL = "https://other.invalid/" },
		func(o *HTTPActionOptions) { o.Operation = "bad operation" },
		func(o *HTTPActionOptions) { o.Store = &al.Memory{} },
		func(o *HTTPActionOptions) { o.Bearer = "synthetic" },
		func(o *HTTPActionOptions) { o.Replay = []HTTPReply{{"before", "ok"}, {"after", "ok"}} },
	} {
		input, opts := actionExample("https://example.invalid")
		opts.Replay = nil
		edit(&opts)
		if p, err := PlanHTTPAction(std.Registry(), []byte(actionDoc), input, opts); err == nil || p.PlanHash != "" {
			t.Fatal(p, err)
		}
	}
	_, opts := actionExample("https://example.invalid")
	opts.Replay = nil
	if _, err := PlanHTTPSequence(std.Registry(), []byte(actionDoc), nil, HTTPSequenceOptions{Gets: opts.Gets}); err == nil {
		t.Fatal("accepted POST in GET plan")
	}
	for _, doc := range []string{
		strings.Replace(actionDoc, " after commit", "", 1),
		strings.Replace(actionDoc, "verified = $steps.check", "verified = true", 1),
		strings.Replace(actionDoc, "verified = $steps.check", "verified = $steps.needed", 1),
	} {
		if p, err := PlanHTTPAction(std.Registry(), []byte(doc), nil, opts); err == nil || p.PlanHash != "" {
			t.Fatal(p, err)
		}
	}
}
