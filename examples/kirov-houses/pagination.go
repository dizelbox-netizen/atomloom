package kirovhouses

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (spec sourceDoc) paginationKeys() (string, string) {
	return "kirov." + spec.site + "_page@1.0.0", "kirov." + spec.site + "_pagination@1.0.0"
}

func (spec sourceDoc) catalogPage(n int) string {
	if spec.site == "m2bomber" {
		if n == 1 {
			return district
		}
		return fmt.Sprintf("%s?page=%d", district, n)
	}
	return mirPage(n)
}

func (spec sourceDoc) pageFormula() string {
	if spec.pageOverride != "" {
		return spec.pageOverride
	}
	stem := spec.anchor + spec.catalogPage(1)
	query := "?page="
	args := "url = $steps.current"
	if spec.site == "mirkvartir" {
		query = "?p="
		args += ", next_page_url = $steps.expected_next"
	}
	return fmt.Sprintf(`loom 1;
formula %s_page;
input state: object;
let current = object.get_string@1.0.0(object = $inputs.state, field = "url");
let page = object.get_int64@1.0.0(object = $inputs.state, field = "page");
let previous = object.get_array@1.0.0(object = $inputs.state, field = "paths");
let next_page = integer.add@1.0.0(left = $steps.page, right = 1);
let next_number = json.encode_int64@1.0.0(value = $steps.next_page);
let expected_next = text.concat@1.0.0(left = %q, right = $steps.next_number);
let catalog = %s(%s);
let links = object.get_array@1.0.0(object = $steps.catalog, field = "paths");
let next_url = object.get_string@1.0.0(object = $steps.catalog, field = "next_url");
let stopped = logic.equal_string@1.0.0(a = $steps.next_url, b = "");
let correct_next = logic.equal_string@1.0.0(a = $steps.next_url, b = $steps.expected_next);
let acceptable = logic.or@1.0.0(a = $steps.stopped, b = $steps.correct_next);
let collected = array.union@1.0.0(left = $steps.previous, right = $steps.links);
let with_paths = object.set_array@1.0.0(object = $inputs.state, field = "paths", value = $steps.collected);
let with_page = object.set_int64@1.0.0(object = $steps.with_paths, field = "page", value = $steps.next_page);
assert next_state when $steps.acceptable then object.set_string@1.0.0(object = $steps.with_page, field = "url", value = $steps.next_url);
output state = $steps.next_state;
output done = $steps.stopped;
`, spec.site, stem+query, spec.bundleKey(), args)
}

func (spec sourceDoc) iteratorFormula() string {
	if spec.iteratorOverride != "" {
		return spec.iteratorOverride
	}
	key, _ := spec.paginationKeys()
	state, _ := json.Marshal(al.Inputs{"url": spec.anchor + spec.catalogPage(1), "page": int64(1), "paths": []any{}})
	return fmt.Sprintf(`loom 1;
formula %s_pagination;
# Следуем только по подтверждённому next; максимум четыре страницы.
iterate pages limit 4 then %s(state = %s);
let state = object.get_object@1.0.0(object = $steps.pages, field = "state");
let done = object.get_bool@1.0.0(object = $steps.pages, field = "done");
let iterations = object.get_int64@1.0.0(object = $steps.pages, field = "iterations");
let paths = object.get_array@1.0.0(object = $steps.state, field = "paths");
output paths = $steps.paths;
output done = $steps.done;
output iterations = $steps.iterations;
`, spec.site, key, state)
}

func (spec sourceDoc) compilePagination(get getPublic) (*al.Plan, error) {
	reg, e := spec.registry(get)
	if e != nil {
		return nil, e
	}
	cat, e := textdsl.Parse([]byte(spec.formula()))
	if e != nil {
		return nil, e
	}
	page, e := textdsl.Parse([]byte(spec.pageFormula()))
	if e != nil {
		return nil, e
	}
	entry, e := textdsl.Parse([]byte(spec.iteratorFormula()))
	if e != nil {
		return nil, e
	}
	name, _ := spec.paginationKeys()
	if len(entry.Inputs) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	result, e := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Read: true},
		Formulas: map[string]al.Formula{spec.bundleKey(): cat, name: page}}).Compile(entry)
	if e != nil {
		return nil, e
	}
	out := result.Explain().Outputs
	if len(out) != 3 || out["paths"] != al.Array || out["done"] != al.Bool || out["iterations"] != al.Int {
		return nil, al.Reject(al.Invalid)
	}
	return result, nil
}

func (spec sourceDoc) walkCatalog(ctx context.Context, get getPublic, stats *documentCounters) ([]string, bool, error) {
	var requested int
	plan, e := spec.compilePagination(func(c context.Context, path string) ([]byte, error) {
		if requested >= 4 || path != spec.catalogPage(requested+1) {
			return nil, al.Reject(al.Denied)
		}
		requested++
		data, e := get(c, path)
		if e == nil {
			stats.CatalogFetched++
		}
		return data, e
	})
	if e != nil {
		return nil, false, e
	}
	guard := &al.Guard{
		Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "catalog-iteration"},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			url, ok := in["url"].(string)
			if !ok || requested >= 4 || s.Key() != readDocumentKey || in["origin"] != spec.anchor ||
				in["limit_bytes"] != spec.max || url != spec.anchor+spec.catalogPage(requested+1) {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: url}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == readDocumentKey && q.Effect == al.Read && requested < 4 && q.Resource == spec.anchor+spec.catalogPage(requested+1) {
				return al.Allow
			}
			return al.Deny
		},
	}
	result, e := plan.Execute(ctx, al.Inputs{}, al.Limits{Guard: guard, Timeout: 24 * time.Second, Bytes: 32 << 20})
	if e != nil {
		return nil, false, e
	}
	if requested == 0 || result["iterations"] != int64(requested) {
		return nil, false, al.Reject(al.Invalid)
	}
	stats.CatalogParsed = int64(requested)
	paths := result["paths"].([]any)
	if len(paths) > 1024 {
		return nil, false, al.Reject(al.Limit)
	}
	for _, value := range paths {
		path, ok := value.(string)
		if !ok || !(sourceDoc{site: spec.site, phase: "card"}).allowed(path) {
			return nil, false, al.Reject(al.Invalid)
		}
	}
	return stringsResult(paths), !result["done"].(bool), nil
}
