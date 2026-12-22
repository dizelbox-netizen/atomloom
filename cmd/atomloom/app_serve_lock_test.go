package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestServeLockVerifiedObjectIsServedWithoutReopeningSource(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	source, e := os.ReadFile(manifest)
	if e != nil {
		t.Fatal(e)
	}
	metadata, e := appLockCommand(ctx, s, appPinArgs("app-lock", manifest, a, b))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(metadata)
	if e != nil {
		t.Fatal(e)
	}
	lock := appLockTestFile(t, filepath.Dir(manifest), "declared.lock.json", raw)
	bind := []string{"--addr", "127.0.0.1:0", "--lock", lock}
	calls := 0
	got, e := appCommandWithListener(ctx, s, appPinArgs("serve", manifest, a, bind, b), func(_ context.Context, address string, app *apphost.Application) error {
		calls++
		if address != "127.0.0.1:0" {
			t.Fatalf("unexpected local address %q", address)
		}
		// Only mutate a scratch fixture after the gate, at the point the
		// actual production command would hand the compiled object to Listen.
		if e := os.WriteFile(manifest, []byte("not an application"), 0600); e != nil {
			t.Fatal(e)
		}
		w := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/reconcile", strings.NewReader(`{"item":{"amount":9223372036854775807}}`))
		request.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(w, request)
		if w.Code != http.StatusOK || string(bytes.TrimSpace(w.Body.Bytes())) != "9223372036854775807" {
			t.Fatalf("gated application was not the compiled handler: %d %s", w.Code, w.Body.String())
		}
		return nil
	})
	if e != nil || got == nil || calls != 1 {
		t.Fatalf("locked serve %+v %v with %d listener calls", got, e, calls)
	}
	if e = os.WriteFile(manifest, source, 0600); e != nil {
		t.Fatal(e)
	}
	if got, e = appCommand(ctx, s, appPinArgs("serve", manifest, a, b, []string{"--lock", lock, "--addr", "0.0.0.0:0"})); got != nil || e == nil || !strings.Contains(e.Error(), "numeric loopback") {
		t.Fatalf("lock bypassed loopback scope: %+v %v", got, e)
	}
	// Legacy pinned dependencies with no lock continue to compile and pass
	// one application to the listener as before.
	if got, e = appCommandWithListener(ctx, s, appPinArgs("serve", manifest, a, b), func(_ context.Context, _ string, _ *apphost.Application) error {
		calls++
		return nil
	}); e != nil || got == nil || calls != 2 {
		t.Fatalf("unlocked serve no longer works: %+v %v calls=%d", got, e, calls)
	}
}

func TestServeLockDriftAndInvalidFlagsNeverCallListener(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	dir := filepath.Dir(manifest)
	source, e := os.ReadFile(manifest)
	if e != nil {
		t.Fatal(e)
	}
	aBytes, e := os.ReadFile(a[1])
	if e != nil {
		t.Fatal(e)
	}
	meta, e := appLockCommand(ctx, s, appPinArgs("app-lock", manifest, a, b))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(meta)
	if e != nil {
		t.Fatal(e)
	}
	lock := appLockTestFile(t, dir, "prior.lock.json", raw)
	missing := filepath.Join(dir, "missing")
	bad := appLockTestFile(t, dir, "bad.lock.json", []byte(`{"schema":1}`))
	whitespace := appLockTestFile(t, dir, "whitespace.json", append(bytes.Clone(source), '\n'))
	changedRoute := appLockTestFile(t, dir, "changed-route.json", bytes.Replace(source, []byte("/reconcile"), []byte("/changed"), 1))
	pack := append(bytes.Clone(aBytes), ' ')
	changedPack := appLockTestFile(t, dir, "changed.pack.json", pack)
	repinned := []string{"--pinned-pack", changedPack, fmt.Sprintf("%x", sha256.Sum256(pack))}
	incorrect := []string{"--pinned-pack", changedPack, a[2]}
	lockFlag := []string{"--lock", lock}
	calls := 0
	listen := func(context.Context, string, *apphost.Application) error { calls++; return nil }
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"manifest whitespace drift", appPinArgs("serve", whitespace, lockFlag, a, b), al.Conflict},
		{"route drift", appPinArgs("serve", changedRoute, lockFlag, a, b), al.Conflict},
		{"correctly repinned source drift", appPinArgs("serve", manifest, lockFlag, repinned, b), al.Conflict},
		{"wrong raw pin", appPinArgs("serve", manifest, lockFlag, incorrect, b), al.Conflict},
		{"missing lock", appPinArgs("serve", manifest, []string{"--lock", missing}, a, b), al.Unavailable},
		{"invalid lock", appPinArgs("serve", manifest, []string{"--lock", bad}, a, b), al.Invalid},
		{"legacy flags before lock", appPinArgs("serve", manifest, []string{"--pack", missing}, lockFlag), al.Invalid},
		{"legacy flags after lock", appPinArgs("serve", manifest, lockFlag, []string{"--pack", missing}), al.Invalid},
		{"duplicate lock", appPinArgs("serve", manifest, lockFlag, lockFlag, a, b), al.Invalid},
		{"check doesn't accept lock", appPinArgs("check-app", manifest, lockFlag, a, b), al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := appCommandWithListener(ctx, s, tc.args, listen)
			if got != nil || !al.Is(e, tc.code) || calls != 0 {
				t.Fatalf("got %+v %v (wanted %s), listener calls=%d", got, e, tc.code, calls)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, e := appCommandWithListener(canceled, s, appPinArgs("serve", manifest, lockFlag, a, b), listen); got != nil || !al.Is(e, al.Canceled) || calls != 0 {
		t.Fatalf("canceled serve reached listener: %+v %v calls=%d", got, e, calls)
	}
}
