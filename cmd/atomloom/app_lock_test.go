package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func appLockTestFile(t *testing.T, dir, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	return path
}

func TestLocalAppLockExactSourceAndSemanticDiff(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	dir := filepath.Dir(manifest)
	src, e := os.ReadFile(manifest)
	if e != nil {
		t.Fatal(e)
	}
	lockResult, e := appLockCommand(ctx, s, appPinArgs("app-lock", manifest, a, b))
	if e != nil {
		t.Fatal(e)
	}
	lock := lockResult.(appLock)
	if lock.ManifestSHA256 != fmt.Sprintf("%x", sha256.Sum256(src)) || !reflect.DeepEqual(lock.PackSHA256, []string{a[2], b[2]}) ||
		len(lock.Routes) != 1 || lock.Routes[0].Path != "/reconcile" || lock.Operations["local.mapper.item@1.0.0"] != lock.Routes[0].PlanSHA256 {
		t.Fatalf("provenance %+v", lock)
	}
	raw, e := json.Marshal(lock)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte(dir)) || bytes.Contains(raw, []byte("lookup.pack.json")) || bytes.Contains(raw, []byte("with")) {
		t.Fatal("lock retained filesystem paths or source body")
	}
	again, e := appLockCommand(ctx, s, appPinArgs("app-lock", manifest, a, b))
	if e != nil || !reflect.DeepEqual(lock, again) {
		t.Fatalf("lock nondeterminism: %+v %v", again, e)
	}
	previous := appLockTestFile(t, dir, "prior.lock.json", append(raw, '\n'))
	verify := func(manifest string, packs ...[]string) appLockComparison {
		t.Helper()
		input := [][]string{{"--lock", previous}}
		got, e := appLockCommand(ctx, s, appPinArgs("verify-app-lock", manifest, append(input, packs...)...))
		if e != nil {
			t.Fatal(e)
		}
		return got.(appLockComparison)
	}
	if got := verify(manifest, a, b); !reflect.DeepEqual(got, appLockComparison{Status: "unchanged", Changed: []string{}}) {
		t.Fatalf("same %+v", got)
	}
	moved := appLockTestFile(t, dir, "copy-of-source.json", src)
	if got := verify(moved, a, b); got.Status != "unchanged" {
		t.Fatalf("path affected lock %+v", got)
	}
	whitespace := appLockTestFile(t, dir, "whitespace.json", append(bytes.Clone(src), '\n'))
	if got := verify(whitespace, a, b); !reflect.DeepEqual(got, appLockComparison{Status: "changed", Changed: []string{"manifest"}}) {
		t.Fatalf("bytes %+v", got)
	}
	route := appLockTestFile(t, dir, "route.json", bytes.Replace(src, []byte("/reconcile"), []byte("/changed"), 1))
	if got := verify(route, a, b); !reflect.DeepEqual(got, appLockComparison{Status: "changed", Changed: []string{"manifest", "routes"}}) {
		t.Fatalf("route %+v", got)
	}
	packRaw, e := os.ReadFile(b[1])
	if e != nil {
		t.Fatal(e)
	}
	revised := bytes.Replace(packRaw, []byte(`{"value":"amount"}`), []byte(`{"value":"revised"}`), 1)
	if bytes.Equal(packRaw, revised) {
		t.Fatal("pack fixture no longer contains target field")
	}
	packPath := appLockTestFile(t, dir, "updated.pack.json", revised)
	explicit := []string{"--pinned-pack", packPath, fmt.Sprintf("%x", sha256.Sum256(revised))}
	if got := verify(manifest, a, explicit); !reflect.DeepEqual(got, appLockComparison{Status: "changed", Changed: []string{"packs", "operations", "routes"}}) {
		t.Fatalf("pack behavior %+v", got)
	}
	after, e := os.ReadFile(previous)
	if e != nil || !bytes.Equal(after, append(bytes.Clone(raw), '\n')) {
		t.Fatal("verify modified the supplied lock")
	}
}

func TestLocalAppLockRejectsMalformedOrUnpinnedAndDetectsPackOrder(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	dir := filepath.Dir(manifest)
	extra := []byte(`{"schema":1,"id":"fixture.aux@1.0.0","operations":{"fixture.aux.value@1.0.0":{"schema":1,"name":"aux","inputs":{},"steps":[],"outputs":{"v":{"value":1}}}}}`)
	extraPath := appLockTestFile(t, dir, "extra.pack.json", extra)
	c := []string{"--pinned-pack", extraPath, fmt.Sprintf("%x", sha256.Sum256(extra))}
	got, e := appLockCommand(ctx, s, appPinArgs("app-lock", manifest, c, a, b))
	if e != nil {
		t.Fatal(e)
	}
	lock, e := json.Marshal(got)
	if e != nil {
		t.Fatal(e)
	}
	previous := appLockTestFile(t, dir, "lock.json", lock)
	reordered, e := appLockCommand(ctx, s, appPinArgs("verify-app-lock", manifest, []string{"--lock", previous}, a, b, c))
	if e != nil || !reflect.DeepEqual(reordered, appLockComparison{Status: "changed", Changed: []string{"packs"}}) {
		t.Fatalf("pack order %+v %v", reordered, e)
	}
	for _, tc := range []struct {
		raw  []byte
		code al.Code
	}{
		{[]byte(`{"schema":1}`), al.Invalid},
		{append([]byte(`{"schema":1,`), lock[1:]...), al.Invalid},
		{bytes.Replace(lock, []byte(`"profile":"local-app-v1"`), []byte(`"profile":"other"`), 1), al.Invalid},
		{bytes.Replace(lock, []byte(`"method":"POST"`), []byte(`"unknown":"POST"`), 1), al.Invalid},
		{bytes.Repeat([]byte(" "), appLockMaxBytes+1), al.Limit},
	} {
		bad := appLockTestFile(t, dir, "bad.lock.json", tc.raw)
		if result, e := appLockCommand(ctx, s, appPinArgs("verify-app-lock", manifest, []string{"--lock", bad}, c, a, b)); result != nil || !al.Is(e, tc.code) {
			t.Fatalf("malformed lock %+v %v, want %s", result, e, tc.code)
		}
	}
	missing := filepath.Join(dir, "missing.pack.json")
	for _, args := range [][]string{
		appPinArgs("app-lock", manifest, []string{"--pack", missing}),
		appPinArgs("verify-app-lock", manifest, []string{"--lock", previous, "--pack", missing}),
		appPinArgs("app-lock", manifest, []string{"--addr", "127.0.0.1:0"}),
	} {
		if result, e := appLockCommand(ctx, s, args); result != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("rejected mode %+v %v", result, e)
		}
	}
}

func TestLocalAppLockRelocationAndNativeProfileBoundary(t *testing.T) {
	ctx := context.Background()
	left, right := t.TempDir(), t.TempDir()
	appBytes := []byte(`{"schema":1,"name":"relocation","operations":{},"routes":[{"method":"GET","path":"/value","use":"release.demo.value@1.0.0","format":"json","output":"value"}]}`)
	packBytes := []byte(`{"schema":1,"id":"release.demo@1.0.0","operations":{"release.demo.value@1.0.0":{"schema":1,"name":"reusable","inputs":{},"steps":[{"id":"call","use":"fixture.native@1.0.0","with":{}}],"outputs":{"value":{"ref":"steps.call"}}}}}`)
	packPin := fmt.Sprintf("%x", sha256.Sum256(packBytes))
	firstApp := appLockTestFile(t, left, "app.json", appBytes)
	secondApp := appLockTestFile(t, right, "app-moved.json", appBytes)
	firstPack := appLockTestFile(t, left, "fixture.pack.json", packBytes)
	secondPack := appLockTestFile(t, right, "fixture-moved.pack.json", packBytes)
	var calls atomic.Int32
	catalog := func(version string, kind al.Kind, value any) al.Snapshot {
		t.Helper()
		var r al.Registry
		if e := r.Register(al.Func{
			Descriptor: al.Spec{Name: "fixture.native", Version: version, Inputs: al.Ports{}, Output: kind, Effect: al.Pure},
			Apply:      func(context.Context, al.Inputs) (any, error) { calls.Add(1); return value, nil },
		}); e != nil {
			t.Fatal(e)
		}
		return r.Snapshot()
	}
	s := catalog("1.0.0", al.String, "first handler")
	a, e := appLockCommand(ctx, s, appPinArgs("app-lock", firstApp, []string{"--pinned-pack", firstPack, packPin}))
	if e != nil {
		t.Fatal(e)
	}
	b, e := appLockCommand(ctx, s, appPinArgs("app-lock", secondApp, []string{"--pinned-pack", secondPack, packPin}))
	if e != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("absolute path affected same bytes: %+v %+v %v", a, b, e)
	}
	lockBytes, e := json.Marshal(a)
	if e != nil {
		t.Fatal(e)
	}
	lock := appLockTestFile(t, right, "previous.lock.json", lockBytes)
	verify := appPinArgs("verify-app-lock", secondApp, []string{"--lock", lock}, []string{"--pinned-pack", secondPack, packPin})
	handlerOnly, e := appLockCommand(ctx, catalog("1.0.0", al.String, "second handler"), verify)
	if e != nil || !reflect.DeepEqual(handlerOnly, appLockComparison{Status: "unchanged", Changed: []string{}}) {
		t.Fatalf("lock misrepresented handler-only drift: %+v %v", handlerOnly, e)
	}
	descriptorChanged, e := appLockCommand(ctx, catalog("1.0.0", al.Int, int64(7)), verify)
	if e != nil || !reflect.DeepEqual(descriptorChanged, appLockComparison{Status: "changed", Changed: []string{"operations", "routes"}}) {
		t.Fatalf("native output descriptor drift not recognized: %+v %v", descriptorChanged, e)
	}
	if result, e := appLockCommand(ctx, catalog("2.0.0", al.String, "new exact key"), verify); result != nil || !al.Is(e, al.Version) {
		t.Fatalf("different exact native version silently coerced: %+v %v", result, e)
	}
	if calls.Load() != 0 {
		t.Fatalf("a lock operation ran a handler %d times", calls.Load())
	}
}
