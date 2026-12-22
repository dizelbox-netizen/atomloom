package webdata

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const postKey = "http.post_json_if@1.0.0"

var operationSyntax = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// HTTPPost is a trusted, exact permission. The formula supplies all three
// atom arguments, including the decision whether to submit this object.
type HTTPPost struct {
	Step string    `json:"step"`
	URL  string    `json:"url"`
	Body al.Inputs `json:"body"`
}

type HTTPActionOptions struct {
	Gets      []HTTPGet   `json:"gets"`
	Post      HTTPPost    `json:"post"`
	Replay    []HTTPReply `json:"-"`
	Bearer    string      `json:"-"`
	Operation string      `json:"operation"`
	Store     al.Store    `json:"-"`
	PlanHash  string      `json:"plan_sha256"`
}

// Delivery describes the submission attempt only. Check Outputs["verified"]
// for the formula's assessment of the observation after that attempt.
type HTTPActionResult struct {
	HTTPResult
	Delivery string `json:"delivery"`
}

// PostJSONIfSpec describes the host-controlled action for offline compilation.
// Only a provider under the action guard can perform the actual POST.
func PostJSONIfSpec() al.Spec {
	return al.Spec{Name: "http.post_json_if", Version: "1.0.0", Inputs: al.Ports{"url": al.String, "body": al.Object, "enabled": al.Bool},
		Effect: al.External, Capabilities: []string{"network.post_json"}, Output: al.String}
}

// RunHTTPAction executes one bounded, guarded read/submit/read workflow.
// Supply a fresh trusted registry without HTTP handlers. A live host must
// preserve its durable transactional Store and reuse Operation on recovery.
// Replay uses only an isolated in-memory journal and synthetic GET bodies.
func RunHTTPAction(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPActionOptions) (HTTPActionResult, error) {
	return runHTTPAction(ctx, registry, formula, input, opts, nil)
}

type preparedHTTPAction struct {
	httpProgram
	input al.Inputs
	body  al.Inputs
}

func prepareHTTPAction(registry *al.Registry, formula []byte, input al.Inputs, opts *HTTPActionOptions, planning bool) (preparedHTTPAction, error) {
	var empty preparedHTTPAction
	if registry == nil || opts.Post.Body == nil || len(opts.Gets) < 2 || opts.Post.Step == "" {
		return empty, al.Reject(al.Invalid)
	}
	seq := HTTPSequenceOptions{Gets: opts.Gets, Bearer: opts.Bearer, Replay: opts.Replay}
	if err := seq.validate(false); err != nil {
		return empty, err
	}
	// Reuse the same exact-origin validation for the write permission.
	if err := (HTTPSequenceOptions{Gets: []HTTPGet{opts.Gets[0], {Step: opts.Post.Step, URL: opts.Post.URL}}}).validate(false); err != nil {
		return empty, err
	}
	if planning {
		if opts.Replay != nil || opts.Bearer != "" || opts.Store != nil || opts.Operation != "" && !operationSyntax.MatchString(opts.Operation) {
			return empty, al.Reject(al.Invalid)
		}
	} else if opts.Replay == nil {
		if opts.Store == nil || !operationSyntax.MatchString(opts.Operation) || opts.PlanHash == "" {
			return empty, al.Reject(al.Denied)
		}
	} else if opts.Store != nil {
		return empty, al.Reject(al.Invalid)
	}
	opts.Gets = slices.Clone(opts.Gets)
	opts.Replay = slices.Clone(opts.Replay)
	body, err := actionObject(opts.Post.Body, 1<<20)
	if err != nil {
		return empty, err
	}
	normalized, err := actionObject(input, al.MaxBytes)
	if err != nil {
		return empty, err
	}
	program, err := compileHTTP(registry, formula, true)
	if err != nil {
		return empty, err
	}
	if opts.PlanHash != "" && program.plan.Hash() != opts.PlanHash {
		return empty, al.Reject(al.Conflict)
	}
	if err := checkActionPlan(program, *opts); err != nil {
		return empty, err
	}
	if !planning || input != nil {
		if err := program.plan.ValidateInputs(normalized); err != nil {
			return empty, al.Reject(al.CodeOf(err))
		}
	}
	return preparedHTTPAction{httpProgram: program, input: normalized, body: body}, nil
}

func runHTTPAction(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPActionOptions, roots *x509.CertPool) (HTTPActionResult, error) {
	return httpRunner{roots: roots}.action(ctx, registry, formula, input, opts)
}

func (r httpRunner) action(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPActionOptions) (HTTPActionResult, error) {
	var empty HTTPActionResult
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	prepared, err := prepareHTTPAction(registry, formula, input, &opts, false)
	if err != nil {
		return empty, err
	}
	plan, reader, normalized := prepared.plan, prepared.reader, prepared.input
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	a := &httpAction{opts: opts, plan: plan.Hash()}
	a.body, _ = json.Marshal(prepared.body)
	if opts.Replay == nil {
		var release func()
		a.client, release, err = r.client(ctx, opts.Gets[0].URL, opts.Bearer, true)
		if err != nil {
			return empty, err
		}
		defer release()
	}
	if err := a.bind(formula, normalized); err != nil {
		return empty, al.Reject(al.CodeOf(err))
	}
	result := HTTPActionResult{HTTPResult: HTTPResult{PlanHash: plan.Hash()}}
	out, err := plan.Execute(context.WithValue(ctx, reader, scopedGET(a.get)), normalized, al.Limits{
		Guard: a.guard(), Workers: 1,
		OnStep: result.onStep(ctx),
	})
	if a.authorizationErr != nil {
		// The generic guard treats all provider failures as uncertain.
		// Here authorization failed before the request could be sent.
		return empty, a.authorizationErr
	}
	if err != nil {
		return HTTPActionResult{Delivery: a.delivery}, al.Reject(al.CodeOf(err))
	}
	if a.next != len(opts.Gets) || a.delivery == "" {
		return empty, al.Reject(al.Denied)
	}
	if opts.Bearer != "" {
		data, err := json.Marshal(out)
		if err != nil || bytes.Contains(data, []byte(opts.Bearer)) {
			return empty, al.Reject(al.Denied)
		}
	}
	result.Outputs = out
	result.Delivery = a.delivery
	return result, nil
}

// Normalize once so the operation pin and the evaluated inputs cannot differ.
func actionObject(in al.Inputs, limit int) (al.Inputs, error) {
	if in == nil {
		in = al.Inputs{}
	}
	b, err := json.Marshal(in)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > limit {
		return nil, al.Reject(al.Limit)
	}
	v, err := al.Decode(b)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return v.(al.Inputs), nil
}

type httpAction struct {
	opts             HTTPActionOptions
	plan             string
	identity         al.Identity
	body             []byte
	previous         bool
	next             int
	delivery         string
	client           *http.Client
	authorizationErr error
}

func (a *httpAction) get(ctx context.Context, url string) (string, error) {
	if a.next >= len(a.opts.Gets) || url != a.opts.Gets[a.next].URL ||
		(a.next == len(a.opts.Gets)-1) != (a.delivery != "") {
		return "", al.Reject(al.Denied)
	}
	i := a.next
	a.next++
	if a.opts.Replay != nil {
		return a.opts.Replay[i].Body, nil
	}
	if err := authorizeHTTP(ctx, a.opts.Gets[i].Step); err != nil {
		return "", err
	}
	body, err := requestText(oneHTTPConnection(ctx), a.client, url, a.opts.Bearer)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(body) || a.opts.Bearer != "" && strings.Contains(body, a.opts.Bearer) {
		return "", al.Reject(al.Denied)
	}
	return body, nil
}

func (a *httpAction) guard() *al.Guard {
	g := httpGETGuard(a.plan, a.identity.Operation, func() HTTPGet {
		if a.next >= len(a.opts.Gets) {
			return HTTPGet{}
		}
		return a.opts.Gets[a.next]
	})
	g.Identity = a.identity
	g.Store = a.opts.Store
	if a.previous || a.opts.Replay != nil {
		// A recheck may compute a different enabled flag. Isolate that new
		// guard request from the original immutable dispatch receipt.
		g.Store = &al.Memory{}
	}
	g.Providers = map[string]al.Provider{postKey: a}
	describe, policy := g.Describe, g.Policy
	g.Describe = func(spec al.Spec, in al.Inputs) (al.Terms, error) {
		if spec.Key() != postKey {
			return describe(spec, in)
		}
		if a.next != len(a.opts.Gets)-1 || a.delivery != "" || !a.matches(in) {
			return al.Terms{}, al.Reject(al.Denied)
		}
		return al.Terms{Resource: a.opts.Post.URL}, nil
	}
	g.Policy = func(ctx context.Context, q al.Request) al.Decision {
		if q.Atom != postKey {
			return policy(ctx, q)
		}
		if q.Plan == a.plan && q.Effect == al.External && q.Path == a.opts.Post.Step+".main" &&
			q.Resource == a.opts.Post.URL && a.next == len(a.opts.Gets)-1 && a.delivery == "" &&
			slices.Equal(q.Capabilities, []string{"network.post_json"}) {
			return al.Allow
		}
		return al.Deny
	}
	return g
}

func (a *httpAction) matches(in al.Inputs) bool {
	b, err := json.Marshal(in["body"])
	_, ok := in["enabled"].(bool)
	return len(in) == 3 && ok && in["url"] == a.opts.Post.URL && err == nil && bytes.Equal(b, a.body)
}
