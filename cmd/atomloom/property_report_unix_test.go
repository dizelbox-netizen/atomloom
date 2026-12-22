//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestPropertyReportUsesOnlyLatestCommittedSnapshotAndEvents(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	board := filepath.Join("..", "..", "examples", "regional-listings-board")
	manifest, lock := filepath.Join(board, "app.json"), filepath.Join(board, "app.lock.json")
	rawLock, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir, scan := filepath.Join(root, "registry"), filepath.Join(root, "scan.json")
	args := []string{"property-report", "--store", dir, "--app", manifest, "--lock", lock, appShadowSHA(rawLock)}
	a := propertyTestListing("a-fixture", "active", math.MaxInt64)
	a["title"] = "Киров <img src=x>"
	a["listing_ref"] = "https://no-network.invalid/property-secret"
	a["photo_ref"] = "fixture-photo-secret"
	b := propertyTestListing("b-fixture", "active", 100)
	bSold := propertyTestListing("b-fixture", "sold_confirmed", 100)
	const at = int64(9007199254740993)
	for i, tc := range []struct {
		scan   al.Inputs
		events int
		check  func(string) bool
	}{
		{propertyTestScan(at, true, a, b), 2, func(html string) bool { return strings.Count(html, "<td>new</td>") == 2 }},
		{propertyTestScan(at+1, false, a), 0, func(html string) bool {
			return strings.Contains(html, "b-fixture") && !strings.Contains(html, "<td>missing</td>") &&
				strings.Count(html, "<tr>") == 3 // header and exactly two listing rows
		}},
		{propertyTestScan(at+2, true, a), 1, func(html string) bool {
			return strings.Count(html, "<td>missing</td>") == 2 // listing state and its event
		}},
		{propertyTestScan(at+3, true, a, bSold), 1, func(html string) bool {
			return strings.Count(html, "<td>sold_confirmed</td>") == 2 && !strings.Contains(html, "<td>missing</td>")
		}},
		{propertyTestScan(at+4, true, a, bSold), 0, func(html string) bool {
			return strings.Count(html, "<td>sold_confirmed</td>") == 1 && strings.Count(html, "<tr>") == 3
		}},
	} {
		if _, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", propertyTestWrite(t, scan, tc.scan)}); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		// Rendering must use the lock-free committed reader even while an
		// exclusive writer lock is currently held and no write is happening.
		_, closeStore, err := openExistingEventStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		result, err := propertyReportCommand(ctx, s, args)
		if closeErr := closeStore(); closeErr != nil {
			t.Fatal(closeErr)
		}
		page, ok := result.(propertyReportResult)
		if err != nil || !ok || page.Schema != 1 || page.Status != "rendered" || page.CapturedAt != at+int64(i) ||
			page.Complete != tc.scan["complete"] || page.Listings != 2 || page.Events != tc.events ||
			page.AppLockSHA256 != args[7] || page.PlanSHA256 != "a0b91468a32945c40c20d217b9818ea56e63df494dbaa5d30ce77942c4858cca" ||
			!tc.check(page.HTML) || !strings.Contains(page.HTML, propertyTestScope) {
			t.Fatalf("render %d did not reflect latest snapshot: %+v (%v)", i, page, err)
		}
		if !strings.Contains(page.HTML, "9223372036854775807") || !strings.Contains(page.HTML, "Киров &lt;img src=x&gt;") ||
			strings.Contains(page.HTML, "<img") || strings.Contains(page.HTML, "fixture-photo-secret") ||
			strings.Contains(page.HTML, "https://") || strings.Contains(page.HTML, "Студия «Север»") {
			t.Fatalf("photo/listing references or preset entered page, or exact/escaped data was lost: %s", page.HTML)
		}
		after, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("read-only report mutated store: %v", err)
		}
	}
}

func TestPropertyReportLockAndRoutePreflightDoNotTouchStoreOrDispatch(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := filepath.Join(root, "missing-store")
	var calls atomic.Int64
	var r al.Registry
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.report", Version: "1.0.0", Inputs: al.Ports{"state": al.Object, "events": al.Records},
			Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, _ al.Inputs) (any, error) {
			calls.Add(1)
			return "<p>synthetic</p>", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	s := r.Snapshot()
	makeApp := func(name, routes string) []string {
		t.Helper()
		raw := fmt.Sprintf(`{"schema":1,"name":"report-app","operations":{
			"demo.report@1.0.0":{"schema":1,"name":"render","inputs":{"state":"object","events":"records"},
			  "steps":[{"id":"p","use":"fixture.report@1.0.0","with":{"state":{"ref":"inputs.state"},"events":{"ref":"inputs.events"}}}],
			  "outputs":{"page":{"ref":"steps.p"},"other":{"ref":"steps.p"}}},
			"demo.preset@1.0.0":{"schema":1,"name":"preset","inputs":{},"steps":[],"outputs":{"page":{"value":"preset"}}}
		},"routes":[%s]}`, routes)
		manifest := filepath.Join(root, name+".app.json")
		if err := os.WriteFile(manifest, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		value, err := appLockCommand(ctx, s, []string{"app-lock", manifest})
		if err != nil {
			t.Fatal(err)
		}
		lock := propertyTestWrite(t, filepath.Join(root, name+".lock.json"), value)
		exact, err := os.ReadFile(lock)
		if err != nil {
			t.Fatal(err)
		}
		return []string{"property-report", "--store", store, "--app", manifest, "--lock", lock, appShadowSHA(exact)}
	}
	const validRoute = `{"method":"POST","path":"/report","use":"demo.report@1.0.0","format":"html","output":"page"}`
	base := makeApp("valid", validRoute)
	wrongPin := append([]string(nil), base...)
	wrongPin[7] = strings.Repeat("0", 64)
	stale := append([]string(nil), base...)
	raw, err := os.ReadFile(base[4])
	if err != nil {
		t.Fatal(err)
	}
	stale[4] = filepath.Join(root, "stale.json")
	if err := os.WriteFile(stale[4], append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		code al.Code
	}{
		{wrongPin, al.Conflict},
		{stale, al.Conflict},
		{makeApp("wrong-path", strings.Replace(validRoute, "/report", "/not-report", 1)), al.Conflict},
		{makeApp("wrong-media", strings.Replace(validRoute, `"html"`, `"text"`, 1)), al.Conflict},
		{makeApp("wrong-output", strings.Replace(validRoute, `"page"`, `"other"`, 1)), al.Conflict},
		{makeApp("wrong-inputs", strings.Replace(validRoute, `"demo.report@1.0.0"`, `"demo.preset@1.0.0"`, 1)), al.Conflict},
		{makeApp("extra-method", validRoute+`,{"method":"GET","path":"/report","use":"demo.preset@1.0.0","format":"html","output":"page"}`), al.Conflict},
		{append(append([]string(nil), base...), "--addr", "127.0.0.1:1"), al.Invalid},
		{base, al.Unavailable},
	} {
		got, err := propertyReportCommand(ctx, s, tc.args)
		if got != nil || !al.Is(err, tc.code) || calls.Load() != 0 {
			t.Fatalf("want no output/handler calls and %s before missing store: %+v (%v), calls=%d", tc.code, got, err, calls.Load())
		}
		if _, err := os.Stat(store); !os.IsNotExist(err) {
			t.Fatalf("report created unavailable store: %v", err)
		}
	}
}

func TestPropertyReportProjectionAndLimitsNeverTruncate(t *testing.T) {
	row := propertyTestListing("a-fixture", "active", math.MaxInt64)
	row["price_history"] = []any{al.Inputs{"at": int64(1), "price": propertyTestMoney(99)}}
	r := propertyRegistryRecord{Schema: 1, State: al.Inputs{
		"source": propertyTestSource, "scope": propertyTestScope, "captured_at": int64(2), "listings": []any{row},
	}, History: []propertyRegistryBatch{
		{CapturedAt: 1, Complete: true, Events: propertyTestEvents("a-fixture", "new")},
		{CapturedAt: 2, Complete: false, Events: propertyTestEvents()},
	}}
	raw, count, latest, err := propertyReportInput(r)
	if err != nil || count != 1 || latest.CapturedAt != 2 || latest.Complete || len(latest.Events) != 0 {
		t.Fatalf("wrong latest batch projection: %s, %+v (%v)", raw, latest, err)
	}
	var data any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"price_history", "photo_ref", "listing_ref", "fixture-photo", "fixture-listing", "\"kind\":\"new\""} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Fatalf("projection leaked unused state/history %q: %s", marker, raw)
		}
	}
	if !bytes.Contains(raw, []byte(`"events":[]`)) || !bytes.Contains(raw, []byte(`"minor":9223372036854775807`)) {
		t.Fatalf("projection lost empty batch or precise price: %s", raw)
	}
	rows := make([]any, propertyReportMaxRows)
	for i := range rows {
		rows[i] = row
	}
	r.State["listings"] = rows
	r.History[1].Events = propertyTestEvents("a-fixture", "changed")
	if data, _, _, err := propertyReportInput(r); data != nil || !al.Is(err, al.Limit) {
		t.Fatalf("oversize combined rows were truncated or accepted: out=%d (%v)", len(data), err)
	}
	r.History[1].Events = propertyTestEvents()
	row["title"] = strings.Repeat("q", 1000)
	if data, _, _, err := propertyReportInput(r); data != nil || !al.Is(err, al.Limit) {
		t.Fatalf("oversize projected bytes were truncated or accepted: out=%d (%v)", len(data), err)
	}
	if err := propertyReportHandlerError(appShadowResponse{status: 422, media: "application/json", body: al.Inputs{"error": "limit"}}); !al.Is(err, al.Limit) {
		t.Fatalf("bounded fixture renderer error should remain Limit, got %v", err)
	}
}
