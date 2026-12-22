//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const (
	htmlWorkflowTestSource = "approved-synthetic-snapshot"
	htmlWorkflowTestScope  = "Киров, продажа"
	htmlWorkflowTestSeed   = `<main><article class="listing" data-id="c" data-state="active"><section class="details"><h2>Ранее найденная карточка</h2><p class="price" data-decimal="1.00">учебная цена</p></section></article></main>`
)

func propertyHTMLWorkflowFixture(t *testing.T, name string) al.Inputs {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "listings-html-workflow", name))
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(al.Inputs)
}

func propertyHTMLWorkflowTestStock(t *testing.T, calls *atomic.Int64) al.Snapshot {
	t.Helper()
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	stock := r.Snapshot()
	c := al.Compiler{Atoms: stock}
	var wrapped al.Registry
	for _, key := range []string{propertyWorkflowCards, propertyWorkflowCardsRows, propertyWorkflowScan, propertyRegistryAtom} {
		spec, ok := stock.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if err := wrapped.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return c.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return wrapped.Snapshot()
}

func propertyHTMLWorkflowProfileDoc(t *testing.T, s al.Snapshot, scope, currency string, digits int64) al.Inputs {
	t.Helper()
	fixture := propertyHTMLWorkflowFixture(t, "flow.loom.json")
	initialWith := fixture["steps"].([]any)[0].(al.Inputs)["with"].(al.Inputs)
	profile := al.Inputs{
		"schema": 1, "id": "synthetic-listings", "source": htmlWorkflowTestSource, "scopes": []string{scope},
		"currency": currency, "minor_digits": digits,
		"card_selector": propertyWorkflowValue(initialWith["card_selector"]), "fields": propertyWorkflowValue(initialWith["fields"]),
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	review, err := lab.ReviewListingHTMLProfile(context.Background(), s, raw, appShadowSHA(raw), scope)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := al.Decode([]byte(review.Canonical))
	if err != nil {
		t.Fatal(err)
	}
	return canonical.(al.Inputs)
}

func propertyHTMLWorkflowArgs(dir, pack, packPin, planPin, request string) []string {
	args := propertyWorkflowTestArgs(dir, pack, packPin, planPin, request)
	args[3] = "--html-workflow"
	return args
}

func TestPropertyHTMLWorkflowRunsActualProfileAndPersistsPartialHistory(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int64
	s := propertyHTMLWorkflowTestStock(t, &calls)
	root := t.TempDir()
	dir := filepath.Join(root, "registry")
	doc := propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "RUB", 2)
	pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "capture.pack.json", doc)
	seed := propertyTestWrite(t, filepath.Join(root, "seed.json"), al.Inputs{
		"html": htmlWorkflowTestSeed, "captured_at": int64(100),
	})
	fixture := propertyHTMLWorkflowFixture(t, "input.json")
	next := propertyTestWrite(t, filepath.Join(root, "next.json"), al.Inputs{
		"html": fixture["html"], "captured_at": fixture["captured_at"],
	})
	expected := propertyHTMLWorkflowFixture(t, "expected.json")["report"].(al.Inputs)
	var receipts []propertyWorkflowRun
	for i, file := range []string{seed, next} {
		got, err := propertyRegistryCommand(ctx, s, propertyHTMLWorkflowArgs(dir, pack, packPin, planPin, file))
		r, ok := got.(propertyRegistryImportReport)
		if err != nil || !ok || r.Imports != i+1 || r.Run == nil || calls.Load() != int64(4*(i+1)) {
			t.Fatalf("expected one authored four-step execution: %+v (%v), calls=%d", got, err, calls.Load())
		}
		input, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if r.Run.Operation != propertyWorkflowTestOp || r.Run.PlanSHA256 != planPin || r.Run.PackSHA256 != packPin ||
			r.Run.InputSHA256 != appShadowSHA(input) || r.Run.RunSHA256 != r.Run.digest() || r.Run.HTMLProfile == nil ||
			*r.Run.HTMLProfile != (propertyWorkflowHTMLPricing{Currency: "RUB", MinorDigits: 2}) {
			t.Fatalf("bad HTML-specific durable run metadata: %+v", r.Run)
		}
		receipts = append(receipts, *r.Run)
		if i == 1 {
			actualEvents, _ := json.Marshal(r.Events)
			wantEvents, _ := json.Marshal(expected["events"])
			if !reflect.DeepEqual(r.State, expected["state"]) || !bytes.Equal(actualEvents, wantEvents) {
				t.Fatalf("HTML result differs from independent existing oracle: %+v", r)
			}
			maxPrice := r.State["listings"].([]any)[1].(al.Inputs)["price"].(al.Inputs)["minor"]
			if maxPrice != int64(math.MaxInt64) {
				t.Fatalf("captured decimal did not retain exact MaxInt64 price: %v", maxPrice)
			}
		}
	}
	if receipts[0].RunSHA256 == receipts[1].RunSHA256 {
		t.Fatal("distinct exact requests had the same run identity")
	}
	old := receipts[0]
	old.HTMLProfile = nil
	if old.digest() == receipts[0].RunSHA256 {
		t.Fatal("HTML and CSV share the same identity domain")
	}
	out, err := propertyRegistryCommand(ctx, al.Snapshot{}, []string{"property-status", "--store", dir})
	status, ok := out.(propertyRegistryRecord)
	if err != nil || !ok || calls.Load() != 8 || len(status.History) != 2 ||
		!reflect.DeepEqual(status.History[0].Run, &receipts[0]) || !reflect.DeepEqual(status.History[1].Run, &receipts[1]) ||
		status.History[0].Complete || status.History[1].Complete {
		t.Fatalf("HTML profile receipt/partial flag lost on read-only reopen: %+v (%v)", out, err)
	}
	b, _ := json.Marshal(status)
	if strings.Contains(string(b), "<article") || strings.Contains(string(b), "next.json") || strings.Contains(string(b), "data-state") {
		t.Fatalf("durable registry included raw input HTML or path: %s", b)
	}
}

func TestPropertyHTMLWorkflowRejectsUnverifiedSaleEmptyAndProfileDrift(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int64
	s := propertyHTMLWorkflowTestStock(t, &calls)
	root := t.TempDir()
	dir := filepath.Join(root, "registry")
	p, pin, plan := propertyWorkflowTestPack(t, s, root, "capture.pack.json", propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "RUB", 2))
	run := func(p, pin, plan string, input al.Inputs) (any, error) {
		t.Helper()
		path := propertyTestWrite(t, filepath.Join(root, "input.json"), input)
		return propertyRegistryCommand(ctx, s, propertyHTMLWorkflowArgs(dir, p, pin, plan, path))
	}
	readStore := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	input := func(doc string, at int64) al.Inputs {
		return al.Inputs{"html": doc, "captured_at": at}
	}
	noCards := "<main>no listings in this capture</main>"
	if out, err := run(p, pin, plan, input(noCards, 1)); out != nil || !al.Is(err, al.Unavailable) || calls.Load() != 4 {
		t.Fatalf("zero successful observations must not be a committed empty scan: %+v (%v), calls=%d", out, err, calls.Load())
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("empty scan created registry path: %v", err)
	}
	if _, err := run(p, pin, plan, input(htmlWorkflowTestSeed, 100)); err != nil {
		t.Fatal(err)
	}
	before := readStore()
	newSold := strings.Replace(strings.Replace(htmlWorkflowTestSeed, `data-id="c"`, `data-id="d"`, 1), "active", "sold_confirmed", 1)
	existingSold := strings.Replace(htmlWorkflowTestSeed, "active", "sold_confirmed", 1)
	invalidDecimal := strings.Replace(htmlWorkflowTestSeed, "1.00", "1.001", 1)
	for _, tc := range []struct {
		html string
		code al.Code
	}{
		{newSold, al.Denied},
		{existingSold, al.Denied},
		{noCards, al.Unavailable},
		{invalidDecimal, al.Invalid},
	} {
		if out, err := run(p, pin, plan, input(tc.html, 101)); out != nil ||
			!al.Is(err, tc.code) || !bytes.Equal(before, readStore()) {
			t.Fatalf("untrusted capture changed durable state: %+v (%v), expected %s", out, err, tc.code)
		}
	}
	currentCalls := calls.Load()
	for _, doc := range []al.Inputs{
		propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "USD", 2),
		propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "RUB", 3),
		propertyHTMLWorkflowProfileDoc(t, s, "Другой регион", "RUB", 2),
	} {
		other, otherPin, otherPlan := propertyWorkflowTestPack(t, s, root, "drift.pack.json", doc)
		if out, err := run(other, otherPin, otherPlan, input(htmlWorkflowTestSeed, 101)); out != nil ||
			!al.Is(err, al.Conflict) || calls.Load() != currentCalls || !bytes.Equal(before, readStore()) {
			t.Fatalf("profile drift invoked handlers or mutated state: %+v (%v)", out, err)
		}
	}
	if out, err := run(p, pin, plan, input(htmlWorkflowTestSeed, 100)); out != nil ||
		!al.Is(err, al.Conflict) || calls.Load() != currentCalls || !bytes.Equal(before, readStore()) {
		t.Fatalf("stale capture invoked handlers or mutated state: %+v (%v)", out, err)
	}

	// A historical confirmation provided by a separate trusted scan must
	// remain visible but byte-for-byte unchanged by subsequent HTML.
	confirmed := propertyTestListing("d", "sold_confirmed", 77)
	confirmed["price"] = al.Inputs{"currency": "RUB", "minor": int64(77)}
	trusted := propertyTestWrite(t, filepath.Join(root, "trusted.json"), al.Inputs{
		"source": htmlWorkflowTestSource, "scope": htmlWorkflowTestScope, "captured_at": 101,
		"complete": false, "listings": []al.Inputs{confirmed},
	})
	res, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", trusted})
	if err != nil {
		t.Fatal(err)
	}
	confirmedState := res.(propertyRegistryImportReport).State["listings"].([]any)[1]
	r, err := run(p, pin, plan, input(htmlWorkflowTestSeed, 102))
	if err != nil || !reflect.DeepEqual(r.(propertyRegistryImportReport).State["listings"].([]any)[1], confirmedState) {
		t.Fatalf("absent historical confirmation was changed by HTML: %+v (%v)", r, err)
	}
	before = readStore()
	if out, err := run(p, pin, plan, input(newSold, 103)); out != nil || !al.Is(err, al.Denied) || !bytes.Equal(before, readStore()) {
		t.Fatalf("HTML silently modified a historical confirmation: %+v (%v)", out, err)
	}
}

func TestPropertyHTMLWorkflowRepinnedProfileRebindingFailsBeforeDispatch(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int64
	s := propertyHTMLWorkflowTestStock(t, &calls)
	root := t.TempDir()
	dir := filepath.Join(root, "not-created")
	input := propertyTestWrite(t, filepath.Join(root, "input.json"), al.Inputs{"html": htmlWorkflowTestSeed, "captured_at": 100})
	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
	}{
		{"complete true", func(doc al.Inputs) {
			doc["steps"].([]any)[2].(al.Inputs)["with"].(al.Inputs)["complete"] = al.Inputs{"value": true}
		}},
		{"scope from capture", func(doc al.Inputs) {
			doc["steps"].([]any)[2].(al.Inputs)["with"].(al.Inputs)["scope"] = al.Inputs{"ref": "inputs.html"}
		}},
		{"currency from capture", func(doc al.Inputs) {
			doc["steps"].([]any)[1].(al.Inputs)["with"].(al.Inputs)["currency"] = al.Inputs{"ref": "inputs.html"}
		}},
		{"scale from clock", func(doc al.Inputs) {
			doc["steps"].([]any)[1].(al.Inputs)["with"].(al.Inputs)["minor_digits"] = al.Inputs{"ref": "inputs.captured_at"}
		}},
		{"alternate prior state", func(doc al.Inputs) {
			doc["steps"].([]any)[3].(al.Inputs)["with"].(al.Inputs)["previous"] = al.Inputs{"value": al.Inputs{}}
		}},
		{"forged result", func(doc al.Inputs) {
			doc["outputs"].(al.Inputs)["report"] = al.Inputs{"value": al.Inputs{"state": al.Inputs{}, "events": []any{}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "RUB", 2)
			tc.edit(doc)
			p, pin, plan := propertyWorkflowTestPack(t, s, root, "rebinding.pack.json", doc)
			if out, err := propertyRegistryCommand(ctx, s, propertyHTMLWorkflowArgs(dir, p, pin, plan, input)); out != nil ||
				!al.Is(err, al.Conflict) || calls.Load() != 0 {
				t.Fatalf("repinned capture graph was not sealed: %+v (%v), calls=%d", out, err, calls.Load())
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatalf("repinned unsupported workflow initialized store: %v", err)
			}
		})
	}
	p, pin, plan := propertyWorkflowTestPack(t, s, root, "good.pack.json", propertyHTMLWorkflowProfileDoc(t, s, htmlWorkflowTestScope, "RUB", 2))
	for field, value := range (al.Inputs{"source": "unreviewed", "scope": "unreviewed-area", "complete": true, "previous": al.Inputs{}, "currency": "USD", "minor_digits": int64(3)}) {
		forged := al.Inputs{"html": htmlWorkflowTestSeed, "captured_at": int64(100), field: value}
		path := propertyTestWrite(t, filepath.Join(root, "forged-request.json"), forged)
		if out, err := propertyRegistryCommand(ctx, s, propertyHTMLWorkflowArgs(dir, p, pin, plan, path)); out != nil ||
			!al.Is(err, al.Invalid) || calls.Load() != 0 {
			t.Fatalf("forged request field %s reached the formula: %+v (%v)", field, out, err)
		}
	}
}
