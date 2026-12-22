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

const getKey = "http.get@1.0.0"

// MaxHTTPBearerBytes bounds one RFC 6750 bearer credential, without a newline.
const MaxHTTPBearerBytes = 8192

var bearerSyntax = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)

// HTTPOptions are trusted host settings, never formula inputs. AllowGET must
// identify one exact HTTPS URL. A non-nil Replay supplies a response without
// networking, including when its length is zero. Bearer is live-only.
type HTTPOptions struct {
	AllowGET string `json:"allow_get"`
	Bearer   string `json:"-"`
	Replay   []byte `json:"-"`
}

type HTTPResult struct {
	PlanHash string    `json:"plan_sha256"`
	Outputs  al.Inputs `json:"outputs"`
	Steps    []string  `json:"steps"`
}

type scopedGET func(context.Context, string) (string, error)

// Only a plain call or a mandatory assertion can invoke the reader. Reject
// other effects, nested plans and repeated/optional controls before dispatch.
func httpGETSteps(view al.Preview) ([]string, error) {
	var steps []string
	for _, node := range view.Nodes {
		if len(node.Plans) > 0 {
			return nil, al.Reject(al.Denied)
		}
		for _, spec := range node.Targets {
			if spec.Effect == al.Pure {
				continue
			}
			if spec.Key() != getKey || spec.Effect != al.Read ||
				node.Control != nil && node.Control.Op != "assert" {
				return nil, al.Reject(al.Denied)
			}
			steps = append(steps, node.ID)
		}
	}
	if len(steps) == 0 {
		return nil, al.Reject(al.Denied)
	}
	return steps, nil
}

func singleGETGuard(plan, step, exact string) *al.Guard {
	return httpGETGuard(plan, step, func() HTTPGet { return HTTPGet{Step: step, URL: exact} })
}

func httpGETGuard(plan, operation string, current func() HTTPGet) *al.Guard {
	return &al.Guard{
		Identity: al.Identity{Host: "run-http", Subject: "host", Run: "single", Operation: operation},
		Describe: func(spec al.Spec, in al.Inputs) (al.Terms, error) {
			exact := current().URL
			if exact == "" || spec.Key() != getKey || len(in) != 1 || in["url"] != exact {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: exact}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			allowed := current()
			if allowed.Step != "" && q.Plan == plan && q.Path == allowed.Step+".main" && q.Effect == al.Read && q.Atom == getKey && q.Resource == allowed.URL &&
				len(q.Capabilities) == 1 && q.Capabilities[0] == "network.get" {
				return al.Allow
			}
			return al.Deny
		},
	}
}

// RunHTTP compiles and runs one flat JSON or text formula under a single-URL
// guard. Supply a fresh trusted registry of pure atoms without http.get.
// The registered reader is inert outside this invocation's private context.
func RunHTTP(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPOptions) (HTTPResult, error) {
	return runHTTP(ctx, registry, formula, input, opts, nil)
}

func runHTTP(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPOptions, roots *x509.CertPool) (HTTPResult, error) {
	if len(opts.Replay) > 1<<20 {
		return HTTPResult{}, al.Reject(al.Limit)
	}
	config := HTTPSequenceOptions{Gets: []HTTPGet{{URL: opts.AllowGET}}, Bearer: opts.Bearer}
	if opts.Replay != nil {
		config.Replay = []HTTPReply{{Body: string(opts.Replay)}}
	}
	return runHTTPProfile(ctx, registry, formula, input, config, roots, true)
}

func prepareHTTPSequence(registry *al.Registry, formula []byte, opts *HTTPSequenceOptions, single bool) (httpProgram, error) {
	var empty httpProgram
	if registry == nil {
		return empty, al.Reject(al.Invalid)
	}
	if err := opts.validate(single); err != nil {
		return empty, err
	}
	opts.Gets = slices.Clone(opts.Gets)
	opts.Replay = slices.Clone(opts.Replay)
	program, err := compileHTTP(registry, formula, false)
	if err != nil {
		return empty, err
	}
	steps, err := httpGETSteps(program.view)
	if err != nil || len(steps) != len(opts.Gets) {
		return empty, al.Reject(al.Denied)
	}
	if single {
		opts.Gets[0].Step = steps[0]
	}
	// Explain lists the same topological order consumed by Plan.Execute.
	for i, id := range steps {
		if id != opts.Gets[i].Step {
			return empty, al.Reject(al.Denied)
		}
	}
	return program, nil
}

func runHTTPProfile(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPSequenceOptions, roots *x509.CertPool, single bool) (HTTPResult, error) {
	return httpRunner{roots: roots}.sequence(ctx, registry, formula, input, opts, single)
}

func (r httpRunner) sequence(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPSequenceOptions, single bool) (HTTPResult, error) {
	var empty HTTPResult
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	program, err := prepareHTTPSequence(registry, formula, &opts, single)
	if err != nil {
		return empty, err
	}
	plan, reader := program.plan, program.reader
	next := 0
	current := func() HTTPGet {
		if next >= len(opts.Gets) {
			return HTTPGet{}
		}
		return opts.Gets[next]
	}
	guard := httpGETGuard(plan.Hash(), "sequence", current)
	if single {
		guard = singleGETGuard(plan.Hash(), opts.Gets[0].Step, opts.Gets[0].URL)
	}
	var client *http.Client
	if opts.Replay == nil {
		var release func()
		client, release, err = r.client(ctx, opts.Gets[0].URL, opts.Bearer, !single)
		if err != nil {
			return empty, err
		}
		defer release()
	}
	// Guard.Policy is consulted twice. Only dispatch consumes a permission.
	// All reads are top-level steps, serialized by the execution guard.
	get := scopedGET(func(ctx context.Context, raw string) (string, error) {
		if next >= len(opts.Gets) || raw != opts.Gets[next].URL {
			return "", al.Reject(al.Denied)
		}
		i := next
		next++
		if opts.Replay != nil {
			return opts.Replay[i].Body, nil
		}
		if err := authorizeHTTP(ctx, opts.Gets[i].Step); err != nil {
			return "", err
		}
		if !single {
			ctx = oneHTTPConnection(ctx)
		}
		text, err := requestText(ctx, client, raw, opts.Bearer)
		if err != nil {
			return "", err
		}
		if !utf8.ValidString(text) {
			return "", al.Reject(al.Invalid)
		}
		// An endpoint that echoes Authorization must not feed it to a formula.
		if opts.Bearer != "" && strings.Contains(text, opts.Bearer) {
			return "", al.Reject(al.Denied)
		}
		return text, nil
	})
	result := HTTPResult{PlanHash: plan.Hash()}
	out, err := plan.Execute(context.WithValue(ctx, reader, get), input, al.Limits{
		Guard: guard, Workers: 1,
		OnStep: result.onStep(ctx),
	})
	if err != nil {
		return empty, al.Reject(al.CodeOf(err))
	}
	if next != len(opts.Gets) {
		return empty, al.Reject(al.Denied)
	}
	if opts.Bearer != "" {
		body, err := json.Marshal(out)
		if err != nil || bytes.Contains(body, []byte(opts.Bearer)) {
			return empty, al.Reject(al.Denied)
		}
	}
	result.Outputs = out
	return result, nil
}
