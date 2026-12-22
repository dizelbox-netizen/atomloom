package kirovhouses

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

//go:embed flow.loom
var formula string

func Formula() string { return formula }

const key = "kirov.acquire_catalogs@1.0.0"
const scope = "m2bomber-yuryansky-houses-kirov-outline-v1"
const maxState = 512 << 10

func StatePath() (string, error) {
	home, e := os.UserHomeDir()
	if e != nil || !filepath.IsAbs(home) {
		return "", al.Reject(al.Unavailable)
	}
	return filepath.Join(home, "kirov-houses-registry.json"), nil
}

func Saved(path string) (al.Inputs, error) {
	if !filepath.IsAbs(path) {
		return nil, al.Reject(al.Invalid)
	}
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil || !info.Mode().IsRegular() || info.Size() > maxState {
		return nil, al.Reject(al.Invalid)
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	if after, e := f.Stat(); e != nil || !after.Mode().IsRegular() {
		return nil, al.Reject(al.Invalid)
	}
	b, e := io.ReadAll(io.LimitReader(f, maxState+1))
	if e != nil || len(b) > maxState {
		return nil, al.Reject(al.Unavailable)
	}
	v, e := al.Decode(b)
	s, ok := v.(al.Inputs)
	if e != nil || !ok || s["scope"] != scope || !al.Matches(al.Int, s["saved_at"]) ||
		!al.Matches(al.Records, s["listings"]) || !al.Matches(al.Records, s["changes"]) {
		return nil, al.Reject(al.Invalid)
	}
	if history, present := s["price_history"]; present {
		if _, err := readPriceHistory(history); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func readPriceHistory(raw any) (al.Inputs, error) {
	if raw == nil {
		return al.Inputs{}, nil
	}
	h, ok := raw.(al.Inputs)
	if !ok || len(h) > 4096 {
		return nil, al.Reject(al.Invalid)
	}
	for id, entries := range h {
		points, ok := entries.([]any)
		if id == "" || !ok || len(points) > 24 || !al.Matches(al.Records, points) {
			return nil, al.Reject(al.Invalid)
		}
		var last int64
		for _, entry := range points {
			p := entry.(al.Inputs)
			at, a := p["at"].(int64)
			price, b := p["price_rub"].(int64)
			if !a || !b || len(p) != 2 || at <= 0 || at < last || price <= 0 {
				return nil, al.Reject(al.Invalid)
			}
			last = at
		}
	}
	return h, nil
}

func Refresh(ctx context.Context, path string, onStep func(string, int, int)) (al.Inputs, error) {
	return RefreshObserved(ctx, path, onStep, nil)
}

func RefreshObserved(ctx context.Context, path string, onStep func(string, int, int), onSource func(SourceProgress)) (al.Inputs, error) {
	return RefreshFormula(ctx, path, Formula(), onStep, onSource)
}

// RefreshFormula executes the submitted editor formula, subject to the registry contract.
func RefreshFormula(ctx context.Context, path, source string, onStep func(string, int, int), onSource func(SourceProgress)) (al.Inputs, error) {
	entry, specs, e := workflowParts(source)
	if e != nil {
		return nil, e
	}
	read, e := readRegistrySource(source)
	if e != nil {
		return nil, e
	}
	prepare, e := preparationSource(source)
	if e != nil {
		return nil, e
	}
	publish, e := publicationSource(source)
	if e != nil {
		return nil, e
	}
	program, e := combinedSource(source)
	if e != nil {
		return nil, e
	}
	stages, e := transactionStages(source)
	if e != nil {
		return nil, e
	}
	if len(stages) > 0 {
		if _, e = compileSource(entry); e != nil {
			return nil, e
		}
		a, endA := httpGetter()
		defer endA()
		b, endB := mirGetter()
		defer endB()
		return executeTransaction(ctx, path, specs, program, stages, a, b, waitCard, onSource, onStep, time.Now().UnixMilli())
	}

	return refreshSource(ctx, path, entry, onStep, func(ctx context.Context) (al.Inputs, error) { return scan(ctx, onSource, specs, program) }, read, prepare, publish)
}

func refresh(ctx context.Context, path string, onStep func(string, int, int), provider func(context.Context) (al.Inputs, error)) (al.Inputs, error) {
	return refreshSource(ctx, path, Formula(), onStep, provider)
}

func refreshSource(ctx context.Context, path, source string, onStep func(string, int, int), provider func(context.Context) (al.Inputs, error), snapshotStages ...string) (al.Inputs, error) {
	p, e := compileSource(source)
	if e != nil {
		return nil, e
	}

	if !filepath.IsAbs(path) {
		return nil, al.Reject(al.Invalid)
	}
	if e := os.Mkdir(path+".lock", 0700); e != nil {
		return nil, al.Reject(al.Conflict)
	}
	defer os.Remove(path + ".lock")
	read, prepare, publish := readRegistryFormula, prepareFormula, publishFormula
	if len(snapshotStages) == 2 {
		prepare, publish = snapshotStages[0], snapshotStages[1]
	}
	if len(snapshotStages) == 3 {
		read, prepare, publish = snapshotStages[0], snapshotStages[1], snapshotStages[2]
	}
	prev, e := readRegistry(ctx, path, read)
	if e != nil {
		return nil, e
	}
	before := []any{}
	if len(prev) != 0 {
		var ok bool
		before, ok = prev["listings"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	// Source acquisition is a guarded host adapter, not a pure DSL atom.
	r := new(al.Registry)
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "kirov.acquire_catalogs", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object, Effect: al.Read, Capabilities: []string{"https.read"}}, Apply: func(ctx context.Context, _ al.Inputs) (any, error) { return provider(ctx) }}); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	guard := &al.Guard{Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "read-public-cards"},
		Describe: func(s al.Spec, _ al.Inputs) (al.Terms, error) {
			if s.Key() != key {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: origin + district}, nil
		}, Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == key && q.Resource == origin+district && q.Effect == al.Read {
				return al.Allow
			}
			return al.Deny
		}}
	raw, e := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Invoke(ctx, key, al.Inputs{}, al.Limits{Guard: guard, Bytes: 1 << 20, Timeout: 32 * time.Second})
	if e != nil {
		return nil, e
	}
	report := raw.(al.Inputs)
	candidates, ok := report["rows"].([]any)
	if !ok || !al.Matches(al.Records, candidates) || !validKirovIDs(candidates) || !validKirovIDs(before) {
		return nil, al.Reject(al.Invalid)
	}
	out, e := p.Execute(ctx, al.Inputs{"previous": before, "candidates": candidates, "polygon": polygonInput()}, al.Limits{Bytes: 8 << 20, OnStep: onStep})
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	observed := out["observed"].([]any)
	report["rows"] = observed
	if sources, ok := report["sources"].(al.Inputs); ok {
		counts := map[string]int64{}
		for _, row := range observed {
			if src, ok := row.(al.Inputs)["source"].(string); ok {
				counts[src]++
			}
		}
		for name, v := range sources {
			if source, ok := v.(al.Inputs); ok && source["status"] == "read" {
				source["in_polygon"] = counts[name]
			}
		}
	}

	out, e = prepareRegistry(ctx, prepare, out, report, prev, time.Now().UnixMilli())
	if e != nil {
		return nil, e
	}
	if e = publishRegistry(ctx, path, publish, out); e != nil {
		return nil, e
	}

	return out, nil
}

func validKirovIDs(rows []any) bool {
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		id, good := row["id"].(string)
		if !ok || !good || id == "" {
			return false
		}
	}
	return true
}

// CheckFormula compiles the editor source without running it or opening the registry.
func CheckFormula(source string) (al.FormulaContract, error) {
	p, err := InspectFormula(source)
	if err != nil {
		return al.FormulaContract{}, err
	}
	return p.Contract(), nil
}

// InspectFormula compiles the pure editor plan without selecting any provider.
func InspectFormula(source string) (*al.Plan, error) {
	entry, _, e := workflowParts(source)
	if e != nil {
		return nil, e
	}
	reconcile, e := compileSource(entry)
	if e != nil {
		return nil, e
	}
	stages, e := transactionStages(source)
	if e != nil {
		return nil, e
	}
	if len(stages) == 0 {
		return reconcile, nil
	}
	compiler, e := WorkflowEditorCompiler()
	if e != nil {
		return nil, e
	}
	// The profile compiler has descriptors only: inspecting the authored
	// transaction never opens a file, a journal, or a URL.
	bundle, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return nil, e
	}
	return bundle.Compile(compiler)
}

// FormulaJSON is the same built-in recipe in Studio's usual editor format.
func FormulaJSON() string {
	doc, err := textdsl.Parse([]byte(Formula()))
	if err != nil {
		return ""
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ""
	}
	return string(raw)
}

const MaxEditorSource = 8 << 10

func compileSource(source string) (*al.Plan, error) {
	if len(source) == 0 || len(source) > MaxEditorSource {
		return nil, al.Reject(al.Invalid)
	}
	var doc al.Formula
	var err error
	if strings.HasPrefix(strings.TrimSpace(source), "{") {
		doc, err = al.Parse([]byte(source))
	} else {
		doc, err = textdsl.Parse([]byte(source))
	}
	if err != nil {
		return nil, err
	}
	base, err := textdsl.Parse([]byte(Formula()))
	if err != nil {
		return nil, err
	}
	// Keep the provider, polygon and protected registry outputs unchanged. Grouping
	// is optional presentation metadata, never an input into the persisted records.
	if _, enabled := doc.Outputs["groups"]; !enabled {
		delete(base.Outputs, "groups")
		base.Steps = slices.DeleteFunc(base.Steps, func(s al.Step) bool { return s.ID == "groups" })
	}
	sorted := base.Steps
	actual := slices.Clone(doc.Steps)
	byID := func(a, b al.Step) int { return strings.Compare(a.ID, b.ID) }
	slices.SortFunc(sorted, byID)
	slices.SortFunc(actual, byID)
	if doc.Schema != base.Schema || doc.Name != base.Name || !reflect.DeepEqual(doc.Inputs, base.Inputs) ||
		!reflect.DeepEqual(doc.Outputs, base.Outputs) || !reflect.DeepEqual(actual, sorted) {
		return nil, &al.Error{Code: al.Denied, Stage: "editor", Message: "Шаги чтения, обновления и сравнения защищены. Можно менять порядок, добавлять комментарии или отключить группировку."}
	}

	r := std.Registry()
	if e := registerAddressGrouping(r); e != nil {
		return nil, e
	}
	return (al.Compiler{Atoms: r.Snapshot()}).Compile(doc)
}

// Describe compiles the pure plan and returns its typed schema.
// It does not read a registry, start a run, or contact a source.
func Describe() (al.Inputs, error) {
	p, err := InspectFormula(Formula())
	if err != nil {
		return nil, err
	}
	return al.Inputs{"formula_id": "kirov_houses", "plan_sha256": p.Hash(), "formula": Formula(),
		"contract": p.Contract(), "data_shapes": DataShapes(), "operator_input": al.Inputs{}, "scope": scope,
		"sources": []string{"M2bomber", "МирКвартир"}}, nil
}

func registerAddressGrouping(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "kirov.group_addresses", Version: "1.0.0",
		Inputs: al.Ports{"listings": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { return combineGroups(in["listings"].([]any)), nil }})
}
