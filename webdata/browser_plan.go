package webdata

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const (
	openPage    = "browser.open_page@1.0.0"
	buttonReady = "browser.button_ready@1.0.0"
	clickIf     = "browser.click_if@1.0.0"
	textMatches = "browser.text_matches@1.0.0"
)

// BrowserOperations returns the wire operation for each registered version.
// Both the planner and host inspectors consume this mapping. A caller may
// modify its own copy without changing how a later plan is compiled.
func BrowserOperations() map[string]string {
	return map[string]string{
		openPage: "open", buttonReady: "button", clickIf: "click",
		textMatches: "matches", getKey: "get",
	}
}

// BrowserSpecs returns independent descriptors. These capabilities are
// available only to the bounded browser profile, never the ordinary runner.
func BrowserSpecs() []al.Spec {
	target := func() al.Ports { return al.Ports{"url": al.String, "selector": al.String, "text": al.String} }
	click := target()
	click["enabled"] = al.Bool
	return []al.Spec{
		{Name: "browser.open_page", Version: "1.0.0", Effect: al.Read, Inputs: al.Ports{"url": al.String}, Output: al.String, Capabilities: []string{"browser.navigate"}},
		{Name: "browser.button_ready", Version: "1.0.0", Effect: al.Read, Inputs: target(), Output: al.Bool, Capabilities: []string{"browser.inspect"}},
		{Name: "browser.click_if", Version: "1.0.0", Effect: al.External, Inputs: click, Output: al.String, Capabilities: []string{"browser.click"}},
		{Name: "browser.text_matches", Version: "1.0.0", Effect: al.Read, Inputs: target(), Output: al.Bool, Capabilities: []string{"browser.inspect"}},
		(&Reader{scoped: true}).Atom().Spec(),
	}
}

// BrowserCommand contains data, never executable code. The driver must enforce
// the exact page and the target again at the instant it dispatches a click.
type BrowserCommand struct {
	Op       string `json:"op"`
	URL      string `json:"url"`
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text,omitempty"`
}

type BrowserAction struct {
	Step string `json:"step"`
	Atom string `json:"atom"`
	BrowserCommand
}

type BrowserPlan struct {
	Plan    al.Preview      `json:"plan"`
	Scope   string          `json:"scope_sha256"`
	Actions []BrowserAction `json:"actions"`
	// A mixed plan checks an API predicate, not the last DOM observation.
	VerificationStep string `json:"verification_step,omitempty"`
}

type browserProgram struct {
	BrowserPlan
	plan   *al.Plan
	input  al.Inputs
	click  string
	gets   int
	reader *Reader
}

type browserArgument struct {
	Ref   string `json:"ref"`
	Value any    `json:"value"`
}

func (x browserArgument) resolve(input al.Inputs) string {
	v := x.Value
	if key, ok := strings.CutPrefix(x.Ref, "inputs."); ok {
		v = input[key]
	}
	s, _ := v.(string)
	return s
}

func browserLiteral(s string) bool {
	return len(s) <= 1024 && strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}

// PlanBrowser resolves the exact targets before a driver or a ledger is opened.
// The scope pins the plan and all inputs. Review it in a trusted host before use.
func PlanBrowser(registry *al.Registry, formula []byte, input al.Inputs) (BrowserPlan, error) {
	p, err := compileBrowser(registry, formula, input)
	if err != nil {
		return BrowserPlan{}, err
	}
	return p.BrowserPlan, nil
}

func compileBrowser(registry *al.Registry, formula []byte, input al.Inputs) (*browserProgram, error) {
	if registry == nil || input == nil {
		return nil, al.Reject(al.Invalid)
	}
	normalized, err := actionObject(input, al.MaxBytes)
	if err != nil {
		return nil, err
	}
	// Never install a session-bound handler into the caller's catalog.
	registry = registry.Fork()
	p := &browserProgram{input: normalized, reader: &Reader{scoped: true}}
	for _, spec := range BrowserSpecs() {
		if spec.Key() == getKey {
			if err := registry.Register(p.reader.Atom()); err != nil {
				return nil, al.Reject(al.CodeOf(err))
			}
			continue
		}
		err := registry.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			session, _ := ctx.Value(p).(*browserSession)
			if session == nil || spec.Effect != al.Read {
				return nil, al.Reject(al.Denied)
			}
			return session.read(ctx, spec.Key(), in)
		}})
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
	}
	p.plan, err = textdsl.CompileWorkflowDocument(formula, al.Compiler{Atoms: registry.Snapshot(), Allow: map[al.Effect]bool{al.Read: true, al.External: true}})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if err = p.plan.ValidateInputs(normalized); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	p.Plan = p.plan.Explain()
	if err = p.inspect(); err != nil {
		return nil, err
	}
	pin, err := json.Marshal([]any{"browser/v1", p.Plan.Hash, normalized, p.Actions})
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	p.Scope = actionHash(pin)
	return p, nil
}

// Use an explicit page handle and a strict chain of observations. A constant
// true, a scheduling edge or a transport receipt cannot stand in for evidence.
func (p *browserProgram) inspect() error {
	var doc struct {
		Steps []struct {
			ID   string                     `json:"id"`
			With map[string]browserArgument `json:"with"`
		} `json:"steps"`
		Outputs map[string]browserArgument `json:"outputs"`
	}
	if json.Unmarshal(p.plan.Canonical(), &doc) != nil {
		return al.Reject(al.Invalid)
	}
	args := map[string]map[string]browserArgument{}
	for _, s := range doc.Steps {
		args[s.ID] = s.With
	}
	edges, data := map[string][]string{}, map[string][]string{}
	var page, addr, previous, button, enable string
	var origin *url.URL
	var target BrowserCommand
	denied := al.Reject(al.Denied)
	operations := BrowserOperations()
	for _, n := range p.Plan.Nodes {
		if len(n.Plans) > 0 {
			return denied
		}
		edges[n.ID] = n.Dependencies
		for _, x := range args[n.ID] {
			if id, ok := strings.CutPrefix(x.Ref, "steps."); ok {
				data[n.ID] = append(data[n.ID], id)
			}
		}
		for _, spec := range n.Targets {
			if spec.Effect != al.Pure && (spec.Key() != n.Atom.Key() || n.Control != nil) {
				return denied
			}
		}
		if n.Atom.Effect == al.Pure {
			continue
		}
		if n.Control != nil || len(p.Actions) >= 12 || previous != "" && !actionDepends(edges, n.ID, previous) {
			return denied
		}
		a := args[n.ID]
		key := n.Atom.Key()
		cmd := BrowserCommand{URL: addr, Op: operations[key]}
		if cmd.Op == "" {
			return denied
		}
		if key == openPage {
			if page != "" {
				return denied
			}
			addr = a["url"].resolve(p.input)
			u, err := urlDataURL(addr)
			if err != nil || urlDataHTTP(u) != nil || strings.Contains(addr, "#") || u.String() != addr ||
				u.Scheme != "https" && !(u.Hostname() == "127.0.0.1" && u.Port() != "") {
				return denied
			}
			page, origin = n.ID, u
			cmd.URL = addr
		} else if key == getKey {
			// Resolve and pin the actual address before admitting a driver.
			// Unlike page selectors, API reads never inherit browser cookies.
			address := a["url"].resolve(p.input)
			u, err := urlDataURL(address)
			if origin == nil || err != nil || urlDataHTTP(u) != nil || u.Scheme != origin.Scheme ||
				u.Host != origin.Host || u.String() != address || strings.Contains(address, "#") ||
				p.gets >= MaxHTTPGets {
				return denied
			}
			p.gets++
			cmd.URL = address
		} else {
			if page == "" || a["url"].Ref != "steps."+page {
				return denied
			}
			cmd.Selector, cmd.Text = a["selector"].resolve(p.input), a["text"].resolve(p.input)
			if !browserLiteral(cmd.Selector) || !browserLiteral(cmd.Text) {
				return denied
			}
			switch key {
			case buttonReady:
				if p.click != "" {
					return denied
				}
				button, target = n.ID, cmd
			case clickIf:
				ref, ok := strings.CutPrefix(a["enabled"].Ref, "steps.")
				if !ok || p.click != "" || button == "" || !actionDepends(data, ref, button) ||
					cmd.Selector != target.Selector || cmd.Text != target.Text {
					return denied
				}
				p.click, enable = n.ID, ref
			case textMatches:
				// A text observation has no additional state.
			default:
				return denied
			}
		}
		p.Actions = append(p.Actions, BrowserAction{Step: n.ID, Atom: key, BrowserCommand: cmd})
		previous = n.ID
	}
	if len(p.Actions) < 2 || p.Plan.Outputs["verified"] != al.Bool {
		return denied
	}
	last := p.Actions[len(p.Actions)-1]
	if p.gets == 0 {
		if last.Atom != textMatches || doc.Outputs["verified"].Ref != "steps."+previous {
			return denied
		}
		return nil
	}
	// A read before dispatch must inform the decision. Subsequent reads
	// must inform verification. An ordering dependency alone never suffices.
	verified, ok := strings.CutPrefix(doc.Outputs["verified"].Ref, "steps.")
	if !ok || last.Atom != getKey {
		return denied
	}
	p.VerificationStep = verified
	decision := p.click != ""
	for _, action := range p.Actions {
		if action.Atom == clickIf {
			decision = false
		}
		if action.Atom != getKey {
			continue
		}
		consumer := verified
		if decision {
			consumer = enable
		}
		if !actionDepends(data, consumer, action.Step) {
			return denied
		}
	}
	// Keep live response bodies private. Export only predicates and the
	// transport label of the one guarded click.
	for name, kind := range p.Plan.Outputs {
		if kind != al.Bool && (p.click == "" || doc.Outputs[name].Ref != "steps."+p.click) {
			return denied
		}
	}
	return nil
}
