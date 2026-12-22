package webdata

import (
	"encoding/json"
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxActionStages bounds independently authorized profiles in a single plan.
// The complete sequence and the replay document each have the normal JSON limit.
const MaxActionStages = 16

var stageIdentifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// ActionBinding consumes an earlier, declared output. input[port] is also
// the reviewed expected value, so a link cannot broaden a permission.
type ActionBinding struct {
	Stage  string `json:"stage"`
	Output string `json:"output"`
}

// ActionStagePlan combines the compiled graph and its exact requested
// capabilities. GET and POST entries are permissions, not a dispatch log.
type ActionStagePlan struct {
	ID               string                   `json:"id"`
	Profile          string                   `json:"profile"`
	Plan             al.Preview               `json:"plan"`
	Inputs           al.Ports                 `json:"inputs"`
	Bind             map[string]ActionBinding `json:"bind,omitempty"`
	Actions          []BrowserAction          `json:"actions,omitempty"`
	Requests         []HTTPRequestStep        `json:"requests,omitempty"`
	Gets             []HTTPGet                `json:"gets,omitempty"`
	Post             *HTTPPost                `json:"post,omitempty"`
	BrowserScope     string                   `json:"browser_scope_sha256,omitempty"`
	VerificationStep string                   `json:"verification_step,omitempty"`
}

type ActionSequencePlan struct {
	Schema int               `json:"schema"`
	Scope  string            `json:"scope_sha256"`
	Stages []ActionStagePlan `json:"stages"`
}

type actionStage struct {
	ActionStagePlan
	document []byte
	input    al.Inputs
	reads    int
}

type actionSequence struct {
	registry *al.Registry
	plan     ActionSequencePlan
	stages   []actionStage
}

// PlanActionSequence validates every stage and cross-stage link without
// invoking any atom or opening a connection, driver or journal.
func PlanActionSequence(r *al.Registry, spec []byte) (ActionSequencePlan, error) {
	s, err := compileActionSequence(r, spec)
	if err != nil {
		return ActionSequencePlan{}, err
	}
	return s.plan, nil
}

func sequenceEnvelope(raw []byte) (any, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	obj, ok := v.(al.Inputs)
	if !ok || len(obj) != 2 || obj["schema"] != int64(1) || obj["stages"] == nil {
		return nil, al.Reject(al.Invalid)
	}
	return obj["stages"], nil
}

func compileActionSequence(r *al.Registry, raw []byte) (*actionSequence, error) {
	items, err := sequenceEnvelope(raw)
	if err != nil {
		return nil, err
	}
	rows, ok := items.([]any)
	if r == nil || !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > MaxActionStages {
		return nil, al.Reject(al.Limit)
	}
	s := &actionSequence{registry: r.Fork(), plan: ActionSequencePlan{Schema: 1}}
	previous := make(map[string]al.Ports)
	var hashes [][2]string
	for _, row := range rows {
		m, _ := row.(al.Inputs)
		a, err := compileActionStage(s.registry, m)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if _, dup := previous[a.ID]; dup {
			return nil, al.Reject(al.Invalid)
		}
		for port, b := range a.Bind {
			kind, ok := previous[b.Stage][b.Output]
			if !ok || a.Inputs[port] != kind {
				return nil, al.Reject(al.Invalid)
			}
		}
		previous[a.ID] = a.Plan.Outputs
		hashes = append(hashes, [2]string{a.Plan.Hash, a.BrowserScope})
		s.stages = append(s.stages, a)
		s.plan.Stages = append(s.plan.Stages, a.ActionStagePlan)
	}
	// Include normalized inputs, permissions, ordering, links AND compiled
	// contracts. Formatting and object field order cannot change the pin.
	pin, err := json.Marshal([]any{"action-sequence/v1", rows, hashes})
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	s.plan.Scope = actionHash(pin)
	return s, nil
}

func compileActionStage(registry *al.Registry, m al.Inputs) (actionStage, error) {
	var a actionStage
	invalid := al.Reject(al.Invalid)
	a.ID, _ = m["id"].(string)
	a.Profile, _ = m["profile"].(string)
	doc, _ := m["document"].(al.Inputs)
	a.input, _ = m["input"].(al.Inputs)
	if !stageIdentifier.MatchString(a.ID) || doc == nil || a.input == nil {
		return a, invalid
	}
	var err error
	if a.document, err = json.Marshal(doc); err != nil {
		return a, invalid
	}
	keys := 4
	if raw, exists := m["bind"]; exists {
		links, ok := raw.(al.Inputs)
		if !ok || len(links) == 0 || len(links) > 128 {
			return a, invalid
		}
		keys++
		a.Bind = make(map[string]ActionBinding, len(links))
		for port, value := range links {
			link, _ := value.(al.Inputs)
			stage, _ := link["stage"].(string)
			output, _ := link["output"].(string)
			if _, present := a.input[port]; !present || len(link) != 2 || stage == "" || output == "" {
				return a, invalid
			}
			a.Bind[port] = ActionBinding{Stage: stage, Output: output}
		}
	}
	switch a.Profile {
	case "browser":
		if len(m) != keys {
			return a, invalid
		}
		p, e := compileBrowser(registry, a.document, a.input)
		if e != nil {
			return a, e
		}
		a.Plan, a.Inputs, a.Actions = p.Plan, p.plan.Inputs(), p.Actions
		a.BrowserScope, a.VerificationStep, a.reads = p.Scope, p.VerificationStep, p.gets
	case "http-action", "http-read":
		gets, _ := m["gets"].([]any)
		if len(gets) < 1 || len(gets) > MaxHTTPGets {
			return a, invalid
		}
		keys++
		for _, raw := range gets {
			g, _ := raw.(al.Inputs)
			step, _ := g["step"].(string)
			url, _ := g["url"].(string)
			if len(g) != 2 || step == "" || url == "" {
				return a, invalid
			}
			a.Gets = append(a.Gets, HTTPGet{Step: step, URL: url})
		}
		var p HTTPPlan
		if a.Profile == "http-action" {
			raw, _ := m["post"].(al.Inputs)
			step, _ := raw["step"].(string)
			url, _ := raw["url"].(string)
			body, _ := raw["body"].(al.Inputs)
			if len(m) != keys+1 || len(raw) != 3 || step == "" || url == "" || body == nil {
				return a, invalid
			}
			a.Post = &HTTPPost{Step: step, URL: url, Body: body}
			p, err = PlanHTTPAction(registry.Fork(), a.document, a.input, HTTPActionOptions{Gets: a.Gets, Post: *a.Post})
		} else {
			if len(m) != keys {
				return a, invalid
			}
			p, err = PlanHTTPSequence(registry.Fork(), a.document, a.input, HTTPSequenceOptions{Gets: a.Gets})
		}
		if err != nil {
			return a, err
		}
		a.Plan, a.Inputs, a.Requests = p.Plan, p.Inputs, p.Requests
		a.VerificationStep = actionVerificationStep(doc)
		if a.Post == nil && !observesAllReads(doc, a.VerificationStep, a.Gets) {
			return a, al.Reject(al.Denied)
		}
	default:
		return a, invalid
	}
	if a.Plan.Outputs["verified"] != al.Bool {
		return a, al.Reject(al.Denied)
	}
	if a.VerificationStep == "" {
		a.VerificationStep = actionVerificationStep(doc)
	}
	if a.VerificationStep == "" {
		return a, al.Reject(al.Denied)
	}
	return a, nil
}

func actionVerificationStep(doc al.Inputs) string {
	out, _ := doc["outputs"].(al.Inputs)
	verify, _ := out["verified"].(al.Inputs)
	ref, _ := verify["ref"].(string)
	step, ok := strings.CutPrefix(ref, "steps.")
	if !ok {
		return ""
	}
	return step
}

// A plain read formula may export arbitrary data. To authorize a following
// stage, it must also compute its predicate from every declared observation.
// A depends_on edge only orders steps and is not evidence.
func observesAllReads(doc al.Inputs, verified string, gets []HTTPGet) bool {
	raw, _ := doc["steps"].([]any)
	edges := make(map[string][]string, len(raw))
	for _, v := range raw {
		row, _ := v.(al.Inputs)
		id, _ := row["id"].(string)
		ports, _ := row["with"].(al.Inputs)
		for _, p := range ports {
			arg, _ := p.(al.Inputs)
			ref, _ := arg["ref"].(string)
			if from, ok := strings.CutPrefix(ref, "steps."); ok {
				edges[id] = append(edges[id], from)
			}
		}
	}
	for _, g := range gets {
		if !actionDepends(edges, verified, g.Step) {
			return false
		}
	}
	return true
}
