package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func appPinFixture(t *testing.T) (string, []string, []string) {
	t.Helper()
	d := t.TempDir()
	manifest := filepath.Join(d, "local-app.json")
	doc := []byte(`{"schema":1,"name":"pinned-app","operations":{},"routes":[{"method":"POST","path":"/reconcile","use":"local.mapper.item@1.0.0","format":"json","output":"amount"}]}`)
	if e := os.WriteFile(manifest, doc, 0600); e != nil {
		t.Fatal(e)
	}
	fixture := func(name string) []string {
		t.Helper()
		file, e := filepath.Abs(filepath.Join("../../examples/pinned-map", name))
		if e != nil {
			t.Fatal(e)
		}
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		return []string{"--pinned-pack", file, fmt.Sprintf("%x", sha256.Sum256(raw))}
	}
	return manifest, fixture("lookup.pack.json"), fixture("mapper.pack.json")
}

func appPinArgs(command, manifest string, options ...[]string) []string {
	args := []string{command, manifest}
	for _, group := range options {
		args = append(args, group...)
	}
	return args
}

func TestPinnedLocalAppDependencyParityAndResult(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	got, e := appCommand(ctx, s, appPinArgs("check-app", manifest, a, b))
	if e != nil {
		t.Fatal(e)
	}
	legacy, e := appCommand(ctx, s, appPinArgs("check-app", manifest, []string{"--pack", a[1], "--pack", b[1]}))
	if e != nil || !reflect.DeepEqual(got, legacy) {
		t.Fatalf("legacy/pinned report differs: %+v %+v %v", got, legacy, e)
	}
	app, addr, e := compileAppCommand(ctx, s, appPinArgs("serve", manifest, []string{"--addr", "127.0.0.1:0"}, a, b))
	if e != nil || addr != "127.0.0.1:0" {
		t.Fatalf("listener-free compiler %+v %q %v", app, addr, e)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/reconcile", strings.NewReader(`{"item":{"amount":9223372036854775807}}`))
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(bytes.TrimSpace(rec.Body.Bytes()), []byte(`9223372036854775807`)) {
		t.Fatalf("exact local app response: %d %s", rec.Code, rec.Body.String())
	}
	if got, e = appCommand(ctx, s, appPinArgs("serve", manifest, a, b, []string{"--addr", "0.0.0.0:0"})); got != nil || e == nil || !strings.Contains(e.Error(), "numeric loopback") {
		t.Fatalf("nonloopback address accepted: %+v %v", got, e)
	}
}

func TestPinnedLocalAppRejectsWrongPinsAndUnsupportedModes(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	raw, e := os.ReadFile(a[1])
	if e != nil {
		t.Fatal(e)
	}
	tampered := filepath.Join(filepath.Dir(manifest), "tampered.json")
	if e = os.WriteFile(tampered, append(bytes.Clone(raw), ' '), 0600); e != nil {
		t.Fatal(e)
	}
	missing := filepath.Join(filepath.Dir(manifest), "missing.json")
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"omitted dependency", appPinArgs("check-app", manifest, b), al.Version},
		{"reverse dependency", appPinArgs("check-app", manifest, b, a), al.Version},
		{"missing exact dependency version", appPinArgs("check-app", manifest, a), al.Version},
		{"same JSON different bytes", appPinArgs("check-app", manifest, []string{"--pinned-pack", tampered, a[2]}, b), al.Conflict},
		{"noncanonical digest", appPinArgs("check-app", manifest, []string{"--pinned-pack", missing, strings.ToUpper(a[2])}), al.Invalid},
		{"partial pin flags", appPinArgs("check-app", manifest, []string{"--pinned-pack", missing}), al.Invalid},
		{"mixed legacy then pinned", appPinArgs("check-app", manifest, []string{"--pack", missing}, a), al.Invalid},
		{"mixed pinned then legacy", appPinArgs("serve", manifest, []string{"--pinned-pack", missing, a[2]}, []string{"--pack", b[1]}), al.Invalid},
		{"no addr check-app", appPinArgs("check-app", manifest, a, b, []string{"--addr", "127.0.0.1:0"}), al.Invalid},
		{"no duplicate addr serve", appPinArgs("serve", manifest, []string{"--addr", "127.0.0.1:0", "--addr", "127.0.0.1:0"}, a, b), al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, e := appCommand(ctx, s, tc.args)
			if out != nil || !al.Is(e, tc.code) {
				t.Fatalf("got %+v %v, want %s", out, e, tc.code)
			}
			if _, e = os.Stat(missing); !os.IsNotExist(e) {
				t.Fatal("check/invalid serve wrote to disk")
			}
		})
	}
	t.Run("pinned symlink", func(t *testing.T) {
		link := filepath.Join(filepath.Dir(manifest), "link.json")
		if e := os.Symlink(a[1], link); e != nil {
			t.Skipf("cannot create temporary symlink: %v", e)
		}
		if out, e := appCommand(ctx, s, appPinArgs("check-app", manifest, []string{"--pinned-pack", link, a[2]}, b)); out != nil || !al.Is(e, al.Unavailable) {
			t.Fatalf("pinned pack followed a symlink: %+v %v", out, e)
		}
	})
	large := filepath.Join(filepath.Dir(manifest), "too-large.json")
	if e = os.WriteFile(large, bytes.Repeat([]byte(" "), appPinnedFileBytes+1), 0600); e != nil {
		t.Fatal(e)
	}
	if out, e := appCommand(ctx, s, appPinArgs("check-app", manifest, []string{"--pinned-pack", large, a[2]})); out != nil || !al.Is(e, al.Limit) {
		t.Fatalf("oversized pack not limited before parsing: %+v %v", out, e)
	}
}
