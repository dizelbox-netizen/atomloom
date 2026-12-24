// Command examples runs local scenarios against synthetic data only.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

var scenarios = []string{"web-digest", "log-watch", "status-watch", "bulk-check", "approval-inbox", "ticket-watch", "data-quality", "integer-range-audit", "civil-sla", "work-calendar-overrides", "offline-feed-digest", "xml-attribute-alignment", "xml-attribute-table", "offline-feed-changes", "text-capacity", "metrics-report", "event-sessions", "trailing-telemetry", "column-text-audit", "raster-inspection", "raster-thumbnail-plan", "dependency-ready-frontier", "grouped-export-fill", "zip-release-inventory", "declared-api-field-diff", "explicit-decimal-import", "weighted-batch-summary", "grouped-running-total", "grouped-offset-lag", "lossless-line-delimiters", "nested-record-projection", "record-multiset-reconcile", "compound-column-count", "labeled-interval-overlap", "backward-telemetry-join", "typed-column-aliases", "prioritized-column-selection", "raster-pixel-resize", "rolling-telemetry-envelope", "telemetry-freshness", "inventory-loss-scan", "nested-attachments", "inline-jsonld", "text-parallel", "money-reconciliation", "invoice-total", "html-structure", "merged-html-table", "archive-digest", "tar-inspection", "url-data", "json-paths", "snapshot-reconciliation", "latest-record-revisions", "scoped-registry-presence", "location-pair-review", "composite-record-join", "full-inventory-reconcile", "normalized-source-reconcile", "json-lines-roundtrip", "unicode-word-context", "text-normalization", "grouped-integer-metrics", "interval-coverage", "typed-csv", "typed-csv-roundtrip", "delimited-table-transfer", "dsv-delimiter-audit", "civil-date-interop", "monthly-weekdates", "latency-distribution", "source-coverage", "record-shape", "candidate-tradeoffs", "markdown-structure", "closed-temporal-buckets", "ordered-sequence-patch", "exact-matrix-views", "typed-record-order", "typed-record-pivot", "typed-json-intake", "causal-step-series", "availability-overlap", "earliest-free-slot", "maintenance-window-readiness", "synthetic-sensor-reconciliation", "imported-workbench-plan", "robust-integer-summary", "literal-subtitle-roundtrip", "guarded-json-edits", "weighted-capacity", "scheduled-capacity", "state-transition-audit", "static-table-report", "exact-sensor-fit", "telemetry-sequence-audit", "declared-api-lint", "typed-structure-diagnostics", "text-step-timeout", "text-step-recovery", "dependency-cycle-audit", "text-step-cache", "literal-mail-metadata", "line-change-audit", "exact-measurement-units", "csv-escape-preflight", "json-three-way-review", "join-preflight", "literal-span-review", "fixedwidth-audit", "dependency-slack", "mr-review-policy", "regional-listing-history", "listing-csv-workflow", "mr-inbox-formula", "source-evidence-gate", "listings-html-fields", "listings-html-workflow"}

func read(dir, file string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, file+".json")) }
func compile(dir string) (*al.Plan, al.Inputs, error) {
	return compileSource(dir, false)
}

func compileSource(dir string, textual bool) (*al.Plan, al.Inputs, error) {
	var f al.Formula
	var e error
	if textual {
		var b []byte
		b, e = os.ReadFile(filepath.Join(dir, "flow.loom"))
		if e != nil {
			return nil, nil, e
		}
		f, e = textdsl.Parse(b)
	} else {
		var b []byte
		b, e = read(dir, "flow.loom")
		if e != nil {
			return nil, nil, e
		}
		f, e = al.Parse(b)
	}
	if e != nil {
		return nil, nil, e
	}
	r := std.Registry()
	if e = webdata.Register(r); e != nil {
		return nil, nil, e
	}
	if e = register(r); e != nil {
		return nil, nil, e
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	if !textual {
		c.Allow = map[al.Effect]bool{al.External: true}
	}
	p, e := c.Compile(f)
	if e != nil {
		return nil, nil, e
	}
	b, e := read(dir, "input")
	if e != nil {
		return nil, nil, e
	}
	x, e := al.Decode(b)
	if e != nil {
		return nil, nil, e
	}
	i, ok := x.(al.Inputs)
	if !ok {
		return nil, nil, al.Reject(al.Invalid)
	}
	return p, i, nil
}

func demo(dir string) (al.Inputs, error) {
	return demoSource(dir, false)
}

func demoSource(dir string, textual bool) (al.Inputs, error) {
	p, in, e := compileSource(dir, textual)
	if e != nil {
		return nil, e
	}
	h := newHost()
	out, e := p.Execute(context.Background(), in, h.limits())
	if al.Is(e, al.Pending) {
		if e = al.Approve(h.guard.Store, h.request, time.Now().Add(time.Minute)); e != nil {
			return nil, e
		}
		out, e = p.Execute(context.Background(), in, h.limits())
	}
	if e != nil {
		return nil, e
	}
	raw, e := read(dir, "expected")
	if e != nil {
		return nil, e
	}
	want, e := al.Decode(raw)
	if e != nil || !equalNamedExampleFixture(filepath.Base(dir), want, out) {
		return nil, fmt.Errorf("result differs from fixture: %s", filepath.Base(dir))
	}
	return out, nil
}

func main() {
	names := os.Args[1:]
	textual := len(names) > 0 && names[0] == "--text"
	if textual {
		names = names[1:]
		if len(names) == 0 {
			fmt.Fprintln(os.Stderr, "usage: examples --text SCENARIO")
			os.Exit(2)
		}
	}
	if len(names) == 0 {
		names = scenarios
	}
	for _, n := range names {
		if !slices.Contains(scenarios, n) {
			fmt.Fprintln(os.Stderr, "unknown scenario")
			os.Exit(2)
		}
		out, e := demoSource(filepath.Join("examples", n), textual)
		if e != nil {
			fmt.Fprintln(os.Stderr, n, e)
			os.Exit(1)
		}
		json.NewEncoder(os.Stdout).Encode(al.Inputs{"scenario": n, "result": out})
	}
}

type host struct {
	guard   *al.Guard
	request string
	ledger  *ledger
}

func (h *host) limits() al.Limits { return al.Limits{Guard: h.guard, Workers: 4} }

type ledger struct {
	mu           sync.Mutex
	results      map[string]al.Receipt
	charge       int
	loseResponse bool
}

type simulator struct {
	*ledger
	operation string
}

func (s simulator) Apply(ctx context.Context, k string, in al.Inputs) (al.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prior, ok := s.results[k]; ok {
		return prior, nil
	}
	if s.operation == "approve" {
		v := al.Receipt{Value: true, Confirmed: true}
		s.results[k] = v
		return v, nil
	}
	q := in["quote"].(al.Inputs)
	v := al.Receipt{Value: q, Confirmed: true}
	switch s.operation {
	case "issue":
		tickets := []string{}
		for n := int64(1); n <= q["adults"].(int64)+q["children"].(int64); n++ {
			tickets = append(tickets, fmt.Sprintf("%s-%d", q["offer"], n))
		}
		v.Value = tickets
	case "pay":
		s.charge++
	}
	s.results[k] = v
	if s.operation == "pay" && s.loseResponse {
		return al.Receipt{}, context.DeadlineExceeded
	}
	return v, nil
}

func (s simulator) Lookup(_ context.Context, k string) (al.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.results[k], nil
}

func newHost() *host {
	h := &host{ledger: &ledger{results: map[string]al.Receipt{}}}
	clients := map[string]al.Provider{}
	for _, op := range []string{"book", "pay", "issue", "approve"} {
		clients["sample."+op+"@1.0.0"] = simulator{h.ledger, op}
	}
	h.guard = &al.Guard{
		Identity: al.Identity{Subject: "sample", Host: "local", Run: "run", Operation: "trip"},
		Store:    &al.Memory{}, Providers: clients, Budget: map[string]int64{"RUB": 15000000, "USD": 50},
		Describe: func(s al.Spec, i al.Inputs) (al.Terms, error) {
			if s.Name == "sample.approve" {
				// Recompute from the original request. Never trust an upstream label.
				decision, err := review(i)
				if err != nil || decision != al.Allow {
					return al.Terms{}, al.Reject(al.Denied)
				}
				return al.Terms{Resource: "office", Recipient: "supplies", Org: "demo", Currency: "USD", Minor: i["item"].(al.Inputs)["minor"].(int64)}, nil
			}
			q := i["quote"].(al.Inputs)
			if !validOffer(q) {
				return al.Terms{}, al.Reject(al.Denied)
			}
			t := al.Terms{Resource: q["offer"].(string), Currency: "RUB", Recipient: "airline"}
			if s.Name == "sample.pay" {
				t.Minor = q["minor"].(int64)
			}
			return t, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Subject != "sample" || q.Host != "local" || q.Minor > 15000000 {
				return al.Deny
			}
			if q.Atom == "sample.book@1.0.0" {
				return al.Ask
			}
			return al.Allow
		},
		Notify: func(e al.Event) {
			if e.State == "waiting" {
				h.request = e.RequestID
			}
		},
	}
	return h
}
