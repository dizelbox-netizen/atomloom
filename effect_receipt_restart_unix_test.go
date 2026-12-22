//go:build darwin || linux || freebsd

package atomloom_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// Separate temporary store stands in for a provider that commits once and can
// later look up the receipt. No real provider or network is touched.
type diskAppendProvider struct {
	store            *al.FileStore
	crash            bool
	applies, lookups int
}

func (p *diskAppendProvider) Apply(_ context.Context, key string, in al.Inputs) (al.Receipt, error) {
	p.applies++
	err := p.store.Update(func(s *al.State) error {
		if _, exists := s.Data["receipt/"+key]; exists {
			return al.Reject(al.Conflict)
		}
		s.Data["receipt/"+key] = json.RawMessage("true")
		s.Data["marker/"+in["row"].(string)] = json.RawMessage("true")
		return nil
	})
	if err != nil {
		return al.Receipt{}, err
	}
	if p.crash {
		os.Exit(79)
	}
	return al.Receipt{Confirmed: true, Value: true}, nil
}

func (p *diskAppendProvider) Lookup(_ context.Context, key string) (al.Receipt, error) {
	p.lookups++
	var found bool
	err := p.store.View(func(s al.State) error {
		_, found = s.Data["receipt/"+key]
		return nil
	})
	return al.Receipt{Confirmed: found, Value: true}, err
}

func openDiskAppendTest(t *testing.T, root string, crash bool) (*al.Plan, *al.Guard, *diskAppendProvider) {
	t.Helper()
	writes, err := al.OpenFileStore(filepath.Join(root, "synthetic-provider"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writes.Close() })
	intents, err := al.OpenFileStore(filepath.Join(root, "operator-intents"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = intents.Close() })
	var reg al.Registry
	const name = "demo.synthetic_append"
	const key = name + "@1.0.0"
	ports := al.Ports{"row": al.String}
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports,
		Output: al.Bool, Effect: al.External, Capabilities: []string{"fixture.append"}},
		Apply: func(context.Context, al.Inputs) (any, error) { panic("provider must mediate") }}); err != nil {
		t.Fatal(err)
	}
	f := al.New("receipt_test", ports)
	f.Outputs["recorded"] = f.Add("append", key, al.Args{"row": al.Ref("inputs.row")})
	p, err := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.External: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	provider := &diskAppendProvider{store: writes, crash: crash}
	g := &al.Guard{
		Identity: al.Identity{Subject: "synthetic-test", Host: "test", Run: "before", Operation: "slot-1"},
		Store:    intents, Providers: map[string]al.Provider{key: provider},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == key && q.Subject == "synthetic-test" && q.Host == "test" {
				return al.Allow
			}
			return al.Deny
		},
		Describe: func(_ al.Spec, in al.Inputs) (al.Terms, error) {
			return al.Terms{Resource: "synthetic-test", Revision: in["row"].(string)}, nil
		},
	}
	return p, g, provider
}

func TestEffectReceiptAfterAbruptProviderCommit(t *testing.T) {
	const stateEnv = "ATOMLOOM_TEST_SYNTHETIC_EFFECT_CRASH"
	do := func(p *al.Plan, g *al.Guard, row string) (al.Inputs, error) {
		return p.Execute(t.Context(), al.Inputs{"row": row}, al.Limits{Guard: g})
	}
	if dir := os.Getenv(stateEnv); dir != "" {
		p, g, _ := openDiskAppendTest(t, dir, true)
		_, err := do(p, g, "first")
		t.Fatalf("provider returned after durable update: %v", err)
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestEffectReceiptAfterAbruptProviderCommit$")
	cmd.Env = append(os.Environ(), stateEnv+"="+root)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 79 {
		t.Fatalf("provider did not exit after local commit: %v %s", err, output)
	}
	p, g, provider := openDiskAppendTest(t, root, false)
	g.Identity.Run = "restarted"
	if _, err := do(p, g, "first"); !al.Is(err, al.Conflict) || provider.applies != 0 || provider.lookups != 0 {
		t.Fatalf("changed logical run ID must not cross intent boundary: %v", err)
	}
	// A fresh process must resume the original logical request identity.
	g.Identity.Run = "before"
	if out, err := do(p, g, "first"); err != nil || out["recorded"] != true || provider.applies != 0 || provider.lookups != 1 {
		t.Fatalf("lost reply not reconciled by lookup: %v, %v, %d/%d", out, err, provider.applies, provider.lookups)
	}
	if out, err := do(p, g, "first"); err != nil || out["recorded"] != true || provider.applies != 0 || provider.lookups != 1 {
		t.Fatalf("confirmed replay dispatched provider: %v, %v, %d/%d", out, err, provider.applies, provider.lookups)
	}
	g.Identity.Operation = "slot-2"
	if out, err := do(p, g, "second"); err != nil || out["recorded"] != true || provider.applies != 1 || provider.lookups != 1 {
		t.Fatalf("separate operation did not apply once: %v, %v, %d/%d", out, err, provider.applies, provider.lookups)
	}
	err = provider.store.View(func(s al.State) error {
		if len(s.Data) != 4 || s.Data["marker/first"] == nil || s.Data["marker/second"] == nil {
			t.Fatalf("unexpected durable synthetic effects: %d", len(s.Data))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
