package webdata

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// BrowserDriver is a trusted, private, single-run session. Do must not retry a
// click, follow a redirect, or let a page select its own target. The host is
// responsible for isolating all subresources, popups and credentials.
type BrowserDriver interface {
	Do(context.Context, BrowserCommand) (bool, error)
}

type BrowserOptions struct {
	// Replay supplies the Boolean DOM observations. HTTPReplay holds text
	// bodies indexed by GET step. Either non-nil disables every live option.
	Replay     map[string]bool
	HTTPReplay map[string]string
	// HTTP reads require separate host opt-in, even with a reviewed scope.
	// Bearer is optional, HTTPS only and never passed to the browser.
	AllowGET  bool
	Bearer    string `json:"-"`
	Driver    BrowserDriver
	Scope     string
	Operation string
	Store     al.Store
	Authorize func(context.Context, BrowserAction) error
}

type BrowserResult struct {
	PlanHash string    `json:"plan_sha256"`
	Scope    string    `json:"scope_sha256"`
	Outputs  al.Inputs `json:"outputs"`
	Steps    []string  `json:"steps"`
	Delivery string    `json:"delivery,omitempty"`
	Mode     string    `json:"mode"`
	Recheck  bool      `json:"recheck,omitempty"`
	// Replay only. Never export intermediate objects or values from a live page.
	Checks map[string]bool `json:"checks,omitempty"`
}

type browserSession struct {
	*browserProgram
	opts             BrowserOptions
	id               al.Identity
	previous         bool
	next             int
	ready            bool
	delivery         string
	authorizationErr error
	client           *http.Client
}

// RunBrowser checks the complete graph before driver access. A durable Store
// and a stable Operation protect a click across lost responses and restarts.
// Verification follows the document's DOM or API predicate. An attempt
// alone is never evidence of a backend commit.
func RunBrowser(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts BrowserOptions) (BrowserResult, error) {
	return httpRunner{}.browser(ctx, registry, formula, input, opts)
}

// RunBrowser reuses only the HTTPS transport within a trusted host profile.
// Each run still needs its own authorized browser session and reviewed scope.
func (pool *HTTPPool) RunBrowser(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts BrowserOptions) (BrowserResult, error) {
	if opts.Replay != nil || opts.HTTPReplay != nil {
		return RunBrowser(ctx, registry, formula, input, opts)
	}
	ctx, err := pool.begin(ctx)
	if err != nil {
		return BrowserResult{}, err
	}
	defer pool.state.end()
	return httpRunner{pool: pool.state}.browser(ctx, registry, formula, input, opts)
}

// BrowserReplay checks the flat JSON wire format used by CLI and local hosts.
// The plan checks exact observation IDs and types before executing any step.
func BrowserReplay(values al.Inputs) (BrowserOptions, error) {
	if len(values) == 0 || len(values) > 12 {
		return BrowserOptions{}, al.Reject(al.Invalid)
	}
	opts := BrowserOptions{Replay: map[string]bool{}, HTTPReplay: map[string]string{}}
	for step, raw := range values {
		switch v := raw.(type) {
		case bool:
			opts.Replay[step] = v
		case string:
			if len(v) > 1<<20 || !utf8.ValidString(v) {
				return BrowserOptions{}, al.Reject(al.Invalid)
			}
			opts.HTTPReplay[step] = v
		default:
			return BrowserOptions{}, al.Reject(al.Invalid)
		}
	}
	return opts, nil
}

func (r httpRunner) browser(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts BrowserOptions) (BrowserResult, error) {
	var empty BrowserResult
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	p, err := compileBrowser(registry, formula, input)
	if err != nil {
		return empty, err
	}
	s := &browserSession{browserProgram: p, opts: opts, id: al.Identity{Host: "atomloom.browser.v1", Subject: "host", Run: p.Scope, Operation: "replay"}}
	mode := "live"
	if opts.Replay != nil || opts.HTTPReplay != nil {
		if opts.Driver != nil || opts.Authorize != nil || opts.Scope != "" || opts.Store != nil || opts.Operation != "" || opts.AllowGET || opts.Bearer != "" {
			return empty, al.Reject(al.Invalid)
		}
		mode = "replay"
		s.opts.Replay = map[string]bool{}
		if len(opts.HTTPReplay) != p.gets {
			return empty, al.Reject(al.Invalid)
		}
		s.opts.HTTPReplay = maps.Clone(opts.HTTPReplay)
		size := 0
		for _, a := range p.Actions {
			if a.Atom == getKey {
				body, ok := s.opts.HTTPReplay[a.Step]
				if !ok || !utf8.ValidString(body) {
					return empty, al.Reject(al.Invalid)
				}
				size += len(body)
				if len(body) > 1<<20 || size > al.MaxBytes {
					return empty, al.Reject(al.Limit)
				}
			}
			if a.Atom == buttonReady || a.Atom == textMatches {
				v, ok := opts.Replay[a.Step]
				if !ok {
					return empty, al.Reject(al.Invalid)
				}
				s.opts.Replay[a.Step] = v
			}
		}
		if len(opts.Replay) != len(s.opts.Replay) {
			return empty, al.Reject(al.Invalid)
		}
	} else {
		if opts.Scope != p.Scope || opts.Authorize == nil || opts.Driver == nil || opts.Store == nil || !operationSyntax.MatchString(opts.Operation) {
			return empty, al.Reject(al.Denied)
		}
		if p.gets > 0 && !opts.AllowGET || opts.Bearer != "" && (p.gets == 0 ||
			!strings.HasPrefix(p.Actions[0].URL, "https://") || len(opts.Bearer) > MaxHTTPBearerBytes || !bearerSyntax.MatchString(opts.Bearer)) {
			return empty, al.Reject(al.Denied)
		}
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		s.id.Operation = actionHash([]byte(opts.Operation))
		if p.gets > 0 {
			var release func()
			s.client, release, err = r.client(ctx, p.Actions[0].URL, opts.Bearer, true)
			if err != nil {
				return empty, err
			}
			defer release()
		}
		if p.click != "" {
			if err = reserveOperation(opts.Store, "browser/v1/"+s.id.Operation, p.Scope, s.intentKey(), &s.previous); err != nil {
				return empty, al.Reject(al.CodeOf(err))
			}
		}
	}
	result := BrowserResult{PlanHash: p.Plan.Hash, Scope: p.Scope, Mode: mode, Recheck: s.previous}
	limits := al.Limits{
		Guard: s.guard(), Workers: 1, OnStep: observeSteps(ctx, &result.Steps),
	}
	if mode == "replay" {
		// A fresh in-memory checkpoint captures the actual values of this pass.
		// Never accept prior state or run a second time to explain a decision.
		limits.Checkpoint = &al.Checkpoint{}
	}
	ctx = context.WithValue(ctx, p.reader, scopedGET(s.get))
	out, err := p.plan.Execute(context.WithValue(ctx, p, s), p.input, limits)
	if s.authorizationErr != nil {
		return empty, s.authorizationErr
	}
	if err != nil {
		return BrowserResult{Delivery: s.delivery, Mode: mode, Recheck: s.previous}, al.Reject(al.CodeOf(err))
	}
	if s.next != len(p.Actions) || (s.click != "") != (s.delivery != "") {
		return empty, al.Reject(al.Denied)
	}
	if cp := limits.Checkpoint; cp != nil {
		if len(cp.Results) != len(p.Plan.Nodes) || len(result.Steps) != len(p.Plan.Nodes) {
			return empty, al.Reject(al.Failed)
		}
		result.Checks = make(map[string]bool)
		for i, node := range p.Plan.Nodes {
			if result.Steps[i] != node.ID {
				return empty, al.Reject(al.Failed)
			}
			if node.Atom.Output == al.Bool {
				switch string(cp.Results[i]) {
				case "true":
					result.Checks[node.ID] = true
				case "false":
					result.Checks[node.ID] = false
				default:
					return empty, al.Reject(al.Failed)
				}
			}
		}
	}
	result.Outputs, result.Delivery = out, s.delivery
	return result, nil
}

func (s *browserSession) current() BrowserAction {
	if s.next >= len(s.Actions) {
		return BrowserAction{}
	}
	return s.Actions[s.next]
}

func (s *browserSession) matches(key string, in al.Inputs) bool {
	a := s.current()
	if a.Atom != key || in["url"] != a.URL {
		return false
	}
	if key == openPage || key == getKey {
		return len(in) == 1
	}
	if in["selector"] != a.Selector || in["text"] != a.Text {
		return false
	}
	if key != clickIf {
		return len(in) == 3
	}
	enabled, ok := in["enabled"].(bool)
	return len(in) == 4 && ok && (s.previous || !enabled || s.ready)
}

func (s *browserSession) get(ctx context.Context, address string) (string, error) {
	a := s.current()
	if a.Atom != getKey || address != a.URL {
		return "", al.Reject(al.Denied)
	}
	if s.opts.Replay != nil {
		s.next++
		return s.opts.HTTPReplay[a.Step], nil
	}
	if !s.opts.AllowGET || s.client == nil {
		return "", al.Reject(al.Denied)
	}
	if err := s.authorize(ctx, a); err != nil {
		return "", err
	}
	if err := authorizeHTTP(ctx, a.Step); err != nil {
		return "", err
	}
	body, err := requestText(oneHTTPConnection(ctx), s.client, address, s.opts.Bearer)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(body) || s.opts.Bearer != "" && strings.Contains(body, s.opts.Bearer) {
		return "", al.Reject(al.Denied)
	}
	s.next++
	return body, nil
}

func (s *browserSession) guard() *al.Guard {
	store := s.opts.Store
	if s.previous || s.opts.Replay != nil {
		store = &al.Memory{}
	}
	return &al.Guard{
		Identity: s.id, Store: store, Providers: map[string]al.Provider{clickIf: s},
		Describe: func(spec al.Spec, in al.Inputs) (al.Terms, error) {
			if !s.matches(spec.Key(), in) {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: s.current().URL}, nil
		},
		Policy: func(ctx context.Context, q al.Request) al.Decision {
			a := s.current()
			if ctx.Err() != nil || a.Step == "" || q.Atom != a.Atom || q.Path != a.Step+".main" || q.Plan != s.Plan.Hash || q.Resource != a.URL {
				return al.Deny
			}
			for _, spec := range BrowserSpecs() {
				if q.Atom == spec.Key() && q.Effect == spec.Effect && slices.Equal(q.Capabilities, spec.Capabilities) {
					return al.Allow
				}
			}
			return al.Deny
		},
	}
}

func (s *browserSession) authorize(ctx context.Context, a BrowserAction) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if s.opts.Authorize(ctx, a) != nil {
		return al.Reject(al.Denied)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}

func (s *browserSession) read(ctx context.Context, key string, in al.Inputs) (any, error) {
	if !s.matches(key, in) {
		return nil, al.Reject(al.Denied)
	}
	a := s.current()
	result := key == openPage || s.opts.Replay[a.Step]
	if s.opts.Replay == nil {
		if err := s.authorize(ctx, a); err != nil {
			return nil, err
		}
		var err error
		result, err = s.opts.Driver.Do(ctx, a.BrowserCommand)
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
	}
	s.next++
	if key == openPage {
		if !result {
			return nil, al.Reject(al.Denied)
		}
		return a.URL, nil
	}
	if key == buttonReady {
		s.ready = result
	}
	return result, nil
}

func (s *browserSession) intentKey() string {
	return (al.Request{Identity: s.id, Path: s.click + ".main"}).Key()
}

func (s *browserSession) receipt(label string) (al.Receipt, error) {
	s.next++
	s.delivery = label
	return al.Receipt{Value: label, Confirmed: true}, nil
}

func (s *browserSession) Lookup(_ context.Context, key string) (al.Receipt, error) {
	if s.current().Atom != clickIf || s.opts.Store == nil || key != s.intentKey() {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	label := "unknown"
	err := s.opts.Store.View(func(state al.State) error {
		if row, ok := state.Intents[key]; ok && row.Status == "confirmed" {
			if json.Unmarshal(row.Result, &label) != nil || !slices.Contains([]string{"unknown", "attempted", "skipped"}, label) {
				return al.Reject(al.Conflict)
			}
		}
		return nil
	})
	if err != nil {
		return al.Receipt{}, err
	}
	return s.receipt(label)
}

func (s *browserSession) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if key != s.intentKey() || !s.matches(clickIf, in) || s.delivery != "" {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	if s.previous {
		return s.Lookup(ctx, key)
	}
	if !in["enabled"].(bool) {
		return s.receipt("skipped")
	}
	if s.opts.Replay != nil {
		return s.receipt("simulated")
	}
	a := s.current()
	if err := s.authorize(ctx, a); err != nil {
		s.authorizationErr = err
		return al.Receipt{}, err
	}
	ok, err := s.opts.Driver.Do(ctx, a.BrowserCommand)
	if err != nil {
		return s.receipt("unknown")
	}
	if !ok {
		return s.receipt("skipped")
	}
	return s.receipt("attempted")
}
