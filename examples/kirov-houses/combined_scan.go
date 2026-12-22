package kirovhouses

import (
	"context"
	"fmt"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const parallelKey = "kirov.parallel_sources@1.0.0"

const parallelCatalogsFormula = `loom 1;
formula source_branches;
parallel catalogs workers 2 first kirov.m2bomber_attempt@1.0.0
  case mirkvartir = kirov.mirkvartir_attempt@1.0.0();
output branches = $steps.catalogs;
`

func scopedBranchFormula(site string) string {
	selected := "$steps.found"
	setup := ""
	pointer := "/value/card/result/record"
	if site == "m2bomber" {
		setup = fmt.Sprintf(`let already_seen = logic.in@1.0.0(set = $steps.found, text = %q);
let pinned_and_found = array.union@1.0.0(left = [%q], right = $steps.found);
let missing_anchor = logic.not@1.0.0(a = $steps.already_seen);
let anchored = array.choose@1.0.0(condition = $steps.missing_anchor, yes = $steps.pinned_and_found, no = $steps.found);
`, bootstrapCard, bootstrapCard)
		selected = "$steps.anchored"
		pointer = "/value/card/record"
	}
	return fmt.Sprintf(`loom 1;
formula %s_branch;
let pages = kirov.%s_pagination@1.0.0();
let found = object.get_array@1.0.0(object = $steps.pages, field = "paths");
let complete = object.get_bool@1.0.0(object = $steps.pages, field = "done");
%slet queue = kirov.%s_queue@1.0.0(paths = %s);
let cards = object.get_records@1.0.0(object = $steps.queue, field = "cards");
let successful = records.where_present@1.0.0(rows = $steps.cards, field = "value");
let rows = records.collect_pointer_objects@1.0.0(rows = $steps.successful, pointer = %q, skip_null = true);
let queue_cap = object.get_bool@1.0.0(object = $steps.queue, field = "capped");
let pages_cap = logic.not@1.0.0(a = $steps.complete);
let limited = logic.or@1.0.0(a = $steps.queue_cap, b = $steps.pages_cap);
output rows = $steps.rows;
output cards = $steps.cards;
output limited = $steps.limited;
`, site, site, setup, site, selected, pointer)
}

func scopedAttemptFormula(site string) string {
	return fmt.Sprintf(`loom 1;
formula %s_attempt;
attempt outcome then kirov.%s_branch@1.0.0();
output result = $steps.outcome;
`, site, site)
}

type combinedProgram map[string]string

func defaultCombinedProgram() combinedProgram {
	program := combinedProgram{parallelKey: parallelCatalogsFormula}
	for _, site := range []string{"m2bomber", "mirkvartir"} {
		program["kirov."+site+"_branch@1.0.0"] = scopedBranchFormula(site)
		program["kirov."+site+"_attempt@1.0.0"] = scopedAttemptFormula(site)
	}
	return program
}

func scopedBranchCompiler(specs []sourceDoc, sessions map[string]*scopedReadSession, getters map[string]getPublic, pause func(context.Context) error, program combinedProgram, extend func(*al.Registry) error) (al.Compiler, error) {
	r := std.Registry()
	if e := webdata.Register(r); e != nil {
		return al.Compiler{}, e
	}
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "source.http_read_html", Version: "1.0.0", Inputs: al.Ports{"url": al.String, "origin": al.String, "limit_bytes": al.Int}, Output: al.String, Effect: al.Read, Capabilities: []string{"https.read"}},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			origin, url, limit := in["origin"].(string), in["url"].(string), in["limit_bytes"].(int64)
			session, ok := sessions[origin]
			getter := getters[origin]
			if !ok || getter == nil {
				return nil, al.Reject(al.Denied)
			}
			scopedGet := func(c context.Context, path string) ([]byte, error) {
				if session.card.allowed(path) {
					if e := pause(c); e != nil {
						return nil, al.Reject(al.Canceled)
					}
				}
				body, e := getter(c, path)
				// A source declining its own request is an outage, not permission
				// to use another route or to retry the blocked request.
				if al.Is(e, al.Denied) {
					return nil, al.Reject(al.Unavailable)
				}
				return body, e
			}
			body, e := session.read(ctx, scopedGet, url, limit)
			if e != nil {
				return al.Compiler{}, e
			}
			return string(body), nil
		},
	}); e != nil {
		return al.Compiler{}, e
	}
	definitions := map[string]al.Formula{}
	insert := func(key, source string) error {
		doc, e := textdsl.Parse([]byte(source))
		if e == nil {
			definitions[key] = doc
		}
		return e
	}
	for _, spec := range specs {
		if e := insert(spec.bundleKey(), spec.formula()); e != nil {
			return al.Compiler{}, e
		}
		if spec.phase == "catalog" {
			page, walk := spec.paginationKeys()
			if e := insert(page, spec.pageFormula()); e != nil {
				return al.Compiler{}, e
			}
			if e := insert(walk, spec.iteratorFormula()); e != nil {
				return al.Compiler{}, e
			}
			if e := insert("kirov."+spec.site+"_branch@1.0.0", program["kirov."+spec.site+"_branch@1.0.0"]); e != nil {
				return al.Compiler{}, e
			}
			if e := insert("kirov."+spec.site+"_attempt@1.0.0", program["kirov."+spec.site+"_attempt@1.0.0"]); e != nil {
				return al.Compiler{}, e
			}
		} else {
			item, queue := spec.queueKeys()
			if e := insert(item, spec.queueItemFormula()); e != nil {
				return al.Compiler{}, e
			}
			if e := insert(queue, spec.queueFormula()); e != nil {
				return al.Compiler{}, e
			}
		}
	}
	if extend != nil {
		if e := extend(r); e != nil {
			return al.Compiler{}, e
		}
	}
	return al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}, Formulas: definitions}, nil
}

func compileScopedParallel(specs []sourceDoc, sessions map[string]*scopedReadSession, getters map[string]getPublic, pause func(context.Context) error, program combinedProgram) (*al.Plan, error) {
	compiler, e := scopedBranchCompiler(specs, sessions, getters, pause, program, nil)
	if e != nil {
		return nil, e
	}

	entry, e := textdsl.Parse([]byte(program[parallelKey]))
	if e != nil {
		return nil, e
	}
	if len(entry.Inputs) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	p, e := compiler.Compile(entry)
	if e != nil {
		return nil, e
	}
	out := p.Explain().Outputs
	if len(out) != 1 || out["branches"] != al.Object {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}

func runScopedParallel(ctx context.Context, specs []sourceDoc, first, second getPublic, pause func(context.Context) error) (al.Inputs, error) {
	result, _, e := executeScopedParallel(ctx, specs, first, second, pause, defaultCombinedProgram())
	return result, e
}

func executeScopedParallel(ctx context.Context, specs []sourceDoc, first, second getPublic, pause func(context.Context) error, program combinedProgram) (al.Inputs, map[string]*scopedReadSession, error) {
	sessions := map[string]*scopedReadSession{
		origin:    newScopedReadSession(specs[0], specs[1]),
		mirOrigin: newScopedReadSession(specs[2], specs[3]),
	}
	plan, e := compileScopedParallel(specs, sessions, map[string]getPublic{origin: first, mirOrigin: second}, pause, program)
	if e != nil {
		return nil, sessions, e
	}
	guard := &al.Guard{
		Identity:          al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "parallel-sources"},
		ParallelReadAtoms: map[string]bool{readDocumentKey: true},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			url, ok := in["url"].(string)
			host, _ := in["origin"].(string)
			limit, hasLimit := in["limit_bytes"].(int64)
			session, exists := sessions[host]
			if s.Key() != readDocumentKey || !ok || !exists || !hasLimit || !session.check(url, limit) {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: url}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == readDocumentKey && q.Effect == al.Read && (strings.HasPrefix(q.Resource, origin+"/") || strings.HasPrefix(q.Resource, mirOrigin+"/")) {
				return al.Allow
			}
			return al.Deny
		},
	}
	out, e := plan.Execute(ctx, al.Inputs{}, al.Limits{Guard: guard, Workers: 2, Bytes: 64 << 20, Timeout: 31 * time.Second})
	return out, sessions, e
}
