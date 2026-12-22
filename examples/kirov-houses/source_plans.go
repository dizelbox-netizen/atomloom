package kirovhouses

import (
	"context"
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const readDocumentKey = "source.http_read_html@1.0.0"

type sourceDoc struct {
	site, phase, anchor              string
	rules                            al.Inputs
	max                              int64
	override                         string
	pageOverride, iteratorOverride   string
	queueItemOverride, queueOverride string
}

func documentSpecs() []sourceDoc {
	return []sourceDoc{
		{"m2bomber", "catalog", origin, m2CatalogRules, 1 << 20, "", "", "", "", ""},
		{"m2bomber", "card", origin, nil, 1 << 20, "", "", "", "", ""},
		{"mirkvartir", "catalog", mirOrigin, mirCatalogRules, 4 << 20, "", "", "", "", ""},
		{"mirkvartir", "card", mirOrigin, mirCardRules, 4 << 20, "", "", "", "", ""},
	}
}
func (spec sourceDoc) usesCatalogAtoms() bool {
	return spec.site == "m2bomber" && spec.phase == "catalog"
}

//go:embed m2bomber-card.loom
var m2CardFormula string

//go:embed mirkvartir-catalog.loom
var mirCatalogFormula string

//go:embed mirkvartir-card.loom
var mirCardFormula string

// M2CardFormula returns the portable card parser without its HTTP input provider.
func M2CardFormula() string { return m2CardFormula }

// MirCardFormula returns the maintained card parser without its HTTP provider.
func MirCardFormula() string { return mirCardFormula }

func m2CardAtoms(spec sourceDoc) string { return withDocumentRead(m2CardFormula, spec) }

func withDocumentRead(source string, spec sourceDoc) string {
	fetch := fmt.Sprintf("let html = %s(url = $inputs.url, origin = %q, limit_bytes = %d);", readDocumentKey, spec.anchor, spec.max)
	return strings.ReplaceAll(strings.Replace(source, "input html: string;", fetch, 1), "$inputs.html", "$steps.html")
}

func m2CatalogAtoms(spec sourceDoc) string {
	rules := spec.rules
	choose := func(key string) string { return rules[key].(string) }
	words := []string{}
	for _, v := range rules["house_words"].([]any) {
		words = append(words, regexp.QuoteMeta(v.(string)))
	}
	pattern := "(?i)(^|[^\\pL])(?:" + strings.Join(words, "|") + ")([^\\pL]|$)"
	block := "." + choose("block_class")
	link := block + " " + choose("link_tag") + "." + choose("link_class") + "[href]"
	next := choose("next_tag") + "[rel='" + choose("next_rel") + "'][href]"
	return fmt.Sprintf(`loom 1;
formula m2bomber_catalog;
input url: string;
let html = source.http_read_html@1.0.0(url = $inputs.url, origin = %q, limit_bytes = %d);
let headings = html.select_elements@1.0.0(html = $steps.html, selector = %q);
let sale = records.where_pointer_regex@1.0.0(rows = $steps.headings, pointer = "/text", pattern = %q);
let district = records.where_pointer_regex@1.0.0(rows = $steps.sale, pointer = "/text", pattern = %q);
let area_count = records.count@1.0.0(rows = $steps.district);
let correct_heading = logic.greater@1.0.0(a = $steps.area_count, b = 0);
let blocks = html.select_elements@1.0.0(html = $steps.html, selector = %q);
let block_count = records.count@1.0.0(rows = $steps.blocks);
let has_block = logic.greater@1.0.0(a = $steps.block_count, b = 0);
let valid = logic.and@1.0.0(a = $steps.correct_heading, b = $steps.has_block);
let links = html.select_elements@1.0.0(html = $steps.html, selector = %q);
let house_links = records.where_pointer_regex@1.0.0(rows = $steps.links, pointer = "/text", pattern = %q);
let safe_paths = records.where_pointer_regex@1.0.0(rows = $steps.house_links, pointer = "/attributes/href", pattern = %q);
assert extracted when $steps.valid then records.collect_pointer_strings@1.0.0(rows = $steps.safe_paths, pointer = "/attributes/href");
let nav = html.select_elements@1.0.0(html = $steps.html, selector = %q);
let nav_urls = records.collect_pointer_strings@1.0.0(rows = $steps.nav, pointer = "/attributes/href");
let next_url = array.last_string_or@1.0.0(items = $steps.nav_urls, fallback = "");
output paths = $steps.extracted;
output next_url = $steps.next_url;
`, spec.anchor, spec.max, choose("heading_tag"), regexp.QuoteMeta(choose("heading_deal")), regexp.QuoteMeta(choose("heading_region")), block, link, pattern, choose("allowed_card_path"), next)
}

func (spec sourceDoc) formula() string {
	if spec.override != "" {
		return spec.override
	}
	if spec.site == "m2bomber" {
		if spec.phase == "catalog" {
			return m2CatalogAtoms(spec)
		}
		return m2CardAtoms(spec)
	}
	if spec.phase == "catalog" {
		return withDocumentRead(mirCatalogFormula, spec)
	}
	return withDocumentRead(mirCardFormula, spec)
}

func (spec sourceDoc) allowed(path string) bool {
	if spec.phase == "card" {
		if spec.site == "m2bomber" {
			return cardPath.MatchString(path)
		}
		return mirCardPath.MatchString(path)
	}
	if spec.site == "m2bomber" {
		if path == district {
			return true
		}
		for n := 2; n <= listingPages; n++ {
			if path == fmt.Sprintf("%s?page=%d", district, n) {
				return true
			}
		}
		return false
	}
	for n := 1; n <= mirPages; n++ {
		if path == mirPage(n) {
			return true
		}
	}
	return false
}

func (spec sourceDoc) registry(get getPublic) (*al.Registry, error) {
	reg := std.Registry()
	if e := webdata.Register(reg); e != nil {
		return nil, e
	}
	if err := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "source.http_read_html", Version: "1.0.0", Effect: al.Read, Output: al.String,
			Inputs: al.Ports{"url": al.String, "origin": al.String, "limit_bytes": al.Int}, Capabilities: []string{"https.read"}},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			path, ok := strings.CutPrefix(in["url"].(string), spec.anchor)
			if !ok || !spec.allowed(path) || in["origin"] != spec.anchor || in["limit_bytes"] != spec.max || get == nil {
				return nil, al.Reject(al.Denied)
			}
			b, e := get(ctx, path)
			if e != nil {
				return nil, e
			}
			if int64(len(b)) > spec.max {
				return nil, al.Reject(al.Limit)
			}
			return string(b), nil
		},
	}); err != nil {
		return nil, err
	}
	return reg, nil
}

func (spec sourceDoc) compile(get getPublic) (*al.Plan, error) {
	reg, e := spec.registry(get)
	if e != nil {
		return nil, e
	}

	doc, err := textdsl.Parse([]byte(spec.formula()))
	if err != nil {
		return nil, err
	}
	return (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Compile(doc)
}

func (spec sourceDoc) execute(ctx context.Context, p *al.Plan, url, next string, onStep func(string, int, int)) (al.Inputs, error) {
	path, ok := strings.CutPrefix(url, spec.anchor)
	if !ok || !spec.allowed(path) {
		return nil, al.Reject(al.Denied)
	}
	g := &al.Guard{Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "source-document"},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			if s.Key() != readDocumentKey || in["url"] != url || in["origin"] != spec.anchor || in["limit_bytes"] != spec.max {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: url}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == readDocumentKey && q.Effect == al.Read && q.Resource == url {
				return al.Allow
			}
			return al.Deny
		},
	}
	in := al.Inputs{"url": url}
	if spec.site == "mirkvartir" && spec.phase == "catalog" {
		in["next_page_url"] = next
	}
	result, err := p.Execute(ctx, in, al.Limits{Timeout: 12 * time.Second, Bytes: al.MaxBytes, Guard: g, OnStep: onStep})
	if err != nil {
		return nil, err
	}
	if spec.site == "mirkvartir" && spec.phase == "card" {
		result = result["result"].(al.Inputs)
	}
	if spec.phase == "catalog" {
		paths, ok := result["paths"].([]any)
		next, nok := result["next_url"].(string)
		if !ok || !nok || len(paths) > 256 || len(next) > 512 {
			return nil, al.Reject(al.Invalid)
		}
		for _, v := range paths {
			path, ok := v.(string)
			if !ok || !(sourceDoc{site: spec.site, phase: "card"}).allowed(path) {
				return nil, al.Reject(al.Invalid)
			}
		}
		return result, nil
	}
	if e := spec.verifyCardResult(url, path, result); e != nil {
		return nil, e
	}
	return result, nil
}

func (spec sourceDoc) verifyCardResult(url, path string, result al.Inputs) error {

	record := result["record"]
	if record == nil && spec.site == "mirkvartir" {
		return nil
	}
	row, ok := record.(al.Inputs)
	wantID := cardPath.FindStringSubmatch(path)
	if spec.site == "mirkvartir" {
		wantID = mirCardPath.FindStringSubmatch(path)
	}
	if !ok || len(wantID) != 2 || row["id"] != spec.site+":"+wantID[1] || row["source"] != spec.site || row["url"] != url || row["status"] != "observed" {
		return al.Reject(al.Invalid)
	}
	for _, field := range []string{"title", "address", "description"} {
		if !al.Matches(al.String, row[field]) {
			return al.Reject(al.Invalid)
		}
	}
	lat, lok := row["lat_e6"].(int64)
	lon, xok := row["lon_e6"].(int64)
	rub, pok := row["price_rub"].(int64)
	photos, aok := row["photos"].([]any)
	if !lok || !xok || !pok || !aok || lat < -90_000_000 || lat > 90_000_000 || lon < -180_000_000 || lon > 180_000_000 || rub <= 0 || len(photos) > 8 {
		return al.Reject(al.Invalid)
	}
	for _, item := range photos {
		if !al.Matches(al.String, item) {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func stringsResult(raw []any) []string {
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, v.(string))
	}
	return out
}

// AcquisitionFormulae exposes the exact authored source used for each HTTP
// document. It has no connector or browser access on the inspection path.
func AcquisitionFormulae() []any {
	return describeAcquisition(documentSpecs())
}

func describeAcquisition(specs []sourceDoc) []any {
	out := make([]any, 0, 4)
	for _, spec := range specs {
		p, err := spec.compile(nil)
		if err != nil {
			continue
		}
		out = append(out, al.Inputs{"site": spec.site, "phase": spec.phase, "source": spec.formula(), "plan_hash": p.Hash(), "contract": p.Contract()})
	}
	return out
}

type documentCounters struct{ CatalogFetched, CatalogParsed, CardFetched, CardParsed int64 }

func (m *documentCounters) observe(phase string) func(string, int, int) {
	return func(step string, _, _ int) {
		switch phase + ":" + step {
		case "catalog:html":
			m.CatalogFetched++
		case "catalog:extracted":
			m.CatalogParsed++
		case "card:html":
			m.CardFetched++
		case "card:extracted":
			m.CardParsed++
		}
	}
}

func (m *documentCounters) report() al.Inputs {
	return al.Inputs{"catalog_fetched": m.CatalogFetched, "catalog_parsed": m.CatalogParsed,
		"card_fetched": m.CardFetched, "card_parsed": m.CardParsed}
}
