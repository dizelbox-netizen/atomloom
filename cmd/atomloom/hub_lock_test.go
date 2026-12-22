package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestHubLockCLIPortableAndFailClosed(t *testing.T) {
	data := make([][]byte, 2)
	for i, name := range []string{"mapper.pack.json", "lookup.pack.json"} {
		var e error
		data[i], e = os.ReadFile(filepath.Join("../../examples/pinned-map", name))
		if e != nil {
			t.Fatal(e)
		}
	}
	dirs := []string{t.TempDir(), t.TempDir()}
	paths := make([][]string, 2)
	for i, d := range dirs {
		for j, name := range []string{"формула a.json", "formula b.json"} {
			p := filepath.Join(d, name)
			if e := os.WriteFile(p, data[j], 0600); e != nil {
				t.Fatal(e)
			}
			paths[i] = append(paths[i], p)
		}
	}
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, err bytes.Buffer
		rc := execute(t.Context(), args, &out, &err)
		if want == "" {
			if rc != 0 || err.Len() != 0 {
				t.Fatalf("unexpected failure: %d %s", rc, err.String())
			}
		} else if rc != 1 || out.Len() != 0 || !bytes.Contains(err.Bytes(), []byte(`"code":"`+string(want)+`"`)) {
			t.Fatalf("wanted %s, got %d %s %s", want, rc, out.String(), err.String())
		}
		return out.Bytes()
	}
	op := "local.mapper.item@1.0.0"
	a := call("", "hub-lock", op, "--pack", paths[0][0], appShadowSHA(data[0]), "--pack", paths[0][1], appShadowSHA(data[1]))
	b := call("", "hub-lock", op, "--pack", paths[1][1], appShadowSHA(data[1]), "--pack", paths[1][0], appShadowSHA(data[0]))
	if !bytes.Equal(a, b) || bytes.Contains(a, []byte(dirs[0])) {
		t.Fatalf("nonportable lock %s", a)
	}
	p := filepath.Join(dirs[0], "lock.json")
	if e := os.WriteFile(p, a, 0600); e != nil {
		t.Fatal(e)
	}
	pin := appShadowSHA(a)
	r := call("", "verify-hub-lock", p, pin, "--pack", paths[1][1], "--pack", paths[1][0])
	if !bytes.Contains(r, []byte(`"status":"verified"`)) {
		t.Fatalf("unexpected receipt %s", r)
	}
	call(al.Invalid, "verify-hub-lock", p, pin, "--pack", paths[1][0], "--pack", paths[1][0])
	call(al.Conflict, "verify-hub-lock", p, pin, "--pack", paths[1][1])
	for i, pair := range paths {
		for j, file := range pair {
			got, e := os.ReadFile(file)
			if e != nil || !bytes.Equal(got, data[j]) {
				t.Fatalf("input changed for directory %d: %v", i, e)
			}
		}
	}
	if e := os.WriteFile(paths[1][1], append(bytes.Clone(data[1]), ' '), 0600); e != nil {
		t.Fatal(e)
	}
	call(al.Conflict, "verify-hub-lock", p, pin, "--pack", paths[1][1], "--pack", paths[1][0])
}

func TestHubLockRejectsEffectBeforeExecution(t *testing.T) {
	r := std.Registry()
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test.read", Version: "1.0.0",
		Inputs: al.Ports{"object": al.Object, "field": al.String}, Output: al.Int, Effect: al.Read, Capabilities: []string{"test.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("effect executed"); return nil, nil },
	}); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("../../examples/pinned-map/lookup.pack.json")
	if e != nil {
		t.Fatal(e)
	}
	raw = bytes.ReplaceAll(raw, []byte("object.get_int64@1.0.0"), []byte("test.read@1.0.0"))
	if _, e = hubBuildLock(t.Context(), r.Snapshot(), "local.lookup.read@1.0.0", []packs.PinnedSource{{Bytes: raw, SHA256: appShadowSHA(raw)}}); !al.Is(e, al.Denied) {
		t.Fatalf("expected pure-only lock, got %v", e)
	}
}
