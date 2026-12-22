package kirovhouses

import (
	"context"
	"fmt"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (spec sourceDoc) queueKeys() (string, string) {
	return "kirov." + spec.site + "_queue_item@1.0.0", "kirov." + spec.site + "_queue@1.0.0"
}

func (spec sourceDoc) queueItemFormula() string {
	if spec.queueItemOverride != "" {
		return spec.queueItemOverride
	}
	return fmt.Sprintf(`loom 1;
formula %s_queue_item;
input item: object;
let url = object.get_string@1.0.0(object = $inputs.item, field = "url");
let card = %s(url = $steps.url);
output card = $steps.card;
`, spec.site, spec.bundleKey())
}

func (spec sourceDoc) queueLimit() int {
	if spec.site == "m2bomber" {
		return cardCap
	}
	return mirCardCap
}

func (spec sourceDoc) queueFormula() string {
	if spec.queueOverride != "" {
		return spec.queueOverride
	}
	key, _ := spec.queueKeys()
	collect := ""
	if spec.site == "m2bomber" {
		collect = " collect"
	}
	limit := spec.queueLimit()
	return fmt.Sprintf(`loom 1;
formula %s_queue;
input paths: array;
# Сохраняем порядок; обрабатываем по одной карточке, не чаще 4 в секунду.
let selected = array.take@1.0.0(items = $inputs.paths, count = %d);
let limited = logic.equal_array@1.0.0(a = $steps.selected, b = $inputs.paths);
let capped = logic.not@1.0.0(a = $steps.limited);
let urls = array.prefix_strings@1.0.0(items = $steps.selected, prefix = %q);
let items = array.string_records@1.0.0(items = $steps.urls, field = "url");
map cards workers 1 batch %d rate 4%s then %s(items = $steps.items);
output cards = $steps.cards;
output capped = $steps.capped;
`, spec.site, limit, spec.anchor, limit, collect, key)
}

func (spec sourceDoc) compileQueue(get getPublic) (*al.Plan, error) {
	reg, e := spec.registry(get)
	if e != nil {
		return nil, e
	}
	card, e := textdsl.Parse([]byte(spec.formula()))
	if e != nil {
		return nil, e
	}
	item, e := textdsl.Parse([]byte(spec.queueItemFormula()))
	if e != nil {
		return nil, e
	}
	entry, e := textdsl.Parse([]byte(spec.queueFormula()))
	if e != nil {
		return nil, e
	}
	if len(entry.Inputs) != 1 || entry.Inputs["paths"] != al.Array {
		return nil, al.Reject(al.Invalid)
	}
	key, _ := spec.queueKeys()
	p, e := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Read: true},
		Formulas: map[string]al.Formula{spec.bundleKey(): card, key: item}}).Compile(entry)
	if e != nil {
		return nil, e
	}
	out := p.Explain().Outputs
	if len(out) != 2 || out["cards"] != al.Records || out["capped"] != al.Bool {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}

func (spec sourceDoc) runQueue(ctx context.Context, get getPublic, pause func(context.Context) error, paths []string, stats *documentCounters) ([]any, int, int, bool, error) {
	allowed := map[string]bool{}
	requested := map[string]bool{}
	inputs := make([]any, 0, len(paths))
	for _, p := range paths {
		if !spec.allowed(p) {
			return nil, 0, 0, false, al.Reject(al.Invalid)
		}
		allowed[p] = true
		inputs = append(inputs, p)
	}
	permits := func(path string) bool {
		return allowed[path] && !requested[path] && len(requested) < spec.queueLimit()
	}
	plan, e := spec.compileQueue(func(c context.Context, path string) ([]byte, error) {
		if !permits(path) {
			return nil, al.Reject(al.Denied)
		}
		if e := pause(c); e != nil {
			return nil, al.Reject(al.Canceled)
		}
		// The production pause callback enforces the local request ceiling even
		// if the editable formula omits its gentler author-supplied rate.
		requested[path] = true
		body, e := get(c, path)
		if e == nil {
			stats.CardFetched++
		}
		return body, e
	})
	if e != nil {
		return nil, 0, 0, false, e
	}
	guard := &al.Guard{
		Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "card-queue-" + spec.site},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			url, ok := in["url"].(string)
			path, same := strings.CutPrefix(url, spec.anchor)
			if !ok || !same || !permits(path) || s.Key() != readDocumentKey || in["origin"] != spec.anchor || in["limit_bytes"] != spec.max {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: url}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			path, same := strings.CutPrefix(q.Resource, spec.anchor)
			if q.Atom == readDocumentKey && q.Effect == al.Read && same && permits(path) {
				return al.Allow
			}
			return al.Deny
		},
	}
	result, e := plan.Execute(ctx, al.Inputs{"paths": inputs}, al.Limits{Timeout: 32 * time.Second, Bytes: 48 << 20, Guard: guard})
	if e != nil {
		return nil, 0, 0, false, e
	}
	checked := result["cards"].([]any)
	if len(checked) != len(requested) || len(checked) > spec.queueLimit() {
		return nil, 0, 0, false, al.Reject(al.Invalid)
	}
	rows := []any{}
	failures := 0
	seen := map[string]bool{}
	for _, raw := range checked {
		status := raw.(al.Inputs)
		id, ok := status["id"].(string)
		path, same := strings.CutPrefix(id, spec.anchor)
		if !ok || !same || !requested[path] || seen[path] {
			return nil, 0, 0, false, al.Reject(al.Invalid)
		}
		seen[path] = true
		if code, failed := status["error"].(string); failed {
			if spec.site != "m2bomber" {
				return nil, 0, 0, false, al.Reject(al.Invalid)
			}
			if code == string(al.Denied) {
				return nil, 0, 0, false, al.Reject(al.Denied)
			}
			failures++
			continue
		}
		value, ok := status["value"].(al.Inputs)
		card, has := value["card"].(al.Inputs)
		if !ok || !has {
			return nil, 0, 0, false, al.Reject(al.Invalid)
		}
		if spec.site == "mirkvartir" {
			card, has = card["result"].(al.Inputs)
			if !has {
				return nil, 0, 0, false, al.Reject(al.Invalid)
			}
		}
		if e = spec.verifyCardResult(id, path, card); e != nil {
			if spec.site != "m2bomber" {
				return nil, 0, 0, false, e
			}
			failures++
			continue
		}
		stats.CardParsed++
		if row, ok := card["record"].(al.Inputs); ok {
			rows = append(rows, row)
		}
	}
	return rows, len(checked), failures, result["capped"].(bool) || len(checked) < len(paths), nil
}
