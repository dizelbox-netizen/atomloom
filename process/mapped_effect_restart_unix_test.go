//go:build darwin || linux || freebsd

package process_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

const pageCrashEnv = "ATOMLOOM_TEST_PAGE_EFFECT_DIR"
const pageCrashCode = 78

type pageClock struct{ now time.Time }

func (c *pageClock) Now() time.Time                           { return c.now }
func (*pageClock) Sleep(context.Context, time.Duration) error { return al.Reject(al.Denied) }

// A second local file store stands in for the provider. Its trace counts
// invocations across process boundaries, including the pure test probe.
// Keys are supplied by the real Guard, never reconstructed by the test.
type pageTrace struct {
	Calls    []string
	Receipts map[string]string
}
type pageProvider struct {
	db          al.Store
	crash       bool
	hideReceipt bool
}

func (p *pageProvider) record(fn func(*pageTrace)) error {
	return p.db.Update(func(s *al.State) error {
		tr := pageTrace{Receipts: map[string]string{}}
		if raw := s.Data["trace"]; raw != nil {
			if err := json.Unmarshal(raw, &tr); err != nil {
				return err
			}
		}
		fn(&tr)
		raw, err := json.Marshal(tr)
		s.Data["trace"] = raw
		return err
	})
}
func (p *pageProvider) check(t *testing.T, want ...string) {
	t.Helper()
	var tr pageTrace
	if err := p.db.View(func(s al.State) error { return json.Unmarshal(s.Data["trace"], &tr) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tr.Calls, want) {
		t.Fatalf("calls = %v, want %v", tr.Calls, want)
	}
}
func (p *pageProvider) Apply(_ context.Context, key string, in al.Inputs) (al.Receipt, error) {
	id := in["id"].(string)
	err := p.record(func(tr *pageTrace) {
		tr.Calls = append(tr.Calls, "apply "+id)
		tr.Receipts[key] = id
	})
	if err != nil {
		return al.Receipt{}, err
	}
	if p.crash && id == "B" {
		os.Exit(pageCrashCode)
	}
	return al.Receipt{Confirmed: true, Value: id}, nil
}
func (p *pageProvider) Lookup(_ context.Context, key string) (al.Receipt, error) {
	var id string
	err := p.record(func(tr *pageTrace) {
		id = tr.Receipts[key]
		tr.Calls = append(tr.Calls, "lookup "+id)
	})
	return al.Receipt{Confirmed: id != "" && !p.hideReceipt, Value: id}, err
}

func mappedPage(t *testing.T, provider *pageProvider, version string) *al.Plan {
	t.Helper()
	var reg al.Registry
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.inspect", Version: version, Effect: al.Pure, Inputs: al.Ports{"item": al.Object}, Output: al.String},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			id := in["item"].(al.Inputs)["id"].(string)
			if err := provider.record(func(tr *pageTrace) { tr.Calls = append(tr.Calls, "inspect "+id) }); err != nil {
				return nil, err
			}
			if id == "D" {
				return nil, al.Reject(al.Invalid)
			}
			return id, nil
		}}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.mark", Version: "1.0.0", Effect: al.Write, Capabilities: []string{"fixture.mark"}, Inputs: al.Ports{"id": al.String}, Output: al.String},
		Apply: func(context.Context, al.Inputs) (any, error) { panic("unexpected direct dispatch") }}); err != nil {
		t.Fatal(err)
	}
	item := al.New("item", al.Ports{"item": al.Object})
	id := item.Add("inspect", "fixture.inspect@"+version, al.Args{"item": al.Ref("inputs.item")})
	item.Outputs["marked"] = item.Add("mark", "fixture.mark@1.0.0", al.Args{"id": id})
	f := al.New("page", al.Ports{"rows": al.Records})
	f.Outputs["items"] = f.Block("items", "fixture.item@1.0.0", al.Args{"items": al.Ref("inputs.rows")}, al.Control{Op: "map", Workers: 1, Batch: 4, Collect: true})
	p, err := (al.Compiler{Atoms: reg.Snapshot(), Formulas: map[string]al.Formula{"fixture.item@1.0.0": item}, Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pageSource(_ context.Context, offset int, cursor string) (al.Inputs, string, error) {
	if offset == 0 && cursor == "" {
		return al.Inputs{"rows": []any{al.Inputs{"id": "P"}}}, "first", nil
	}
	if offset != 1 || cursor != "first" {
		return nil, "", al.Reject(al.Conflict)
	}
	return al.Inputs{"rows": []any{al.Inputs{"id": "A"}, al.Inputs{"id": "B"}, al.Inputs{"id": "C"}, al.Inputs{"id": "D"}}}, "last", nil
}

func openPage(t *testing.T, dir string, child bool) (process.Host, *pageProvider, *al.Guard) {
	t.Helper()
	open := al.OpenExistingFileStore
	if child {
		open = al.OpenFileStore
	}
	store := func(name string) *al.FileStore {
		db, err := open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	h := process.Host{DB: store("runs"), Clock: &pageClock{time.Unix(100, 0)}}
	provider := &pageProvider{db: store("provider"), crash: child, hideReceipt: true}
	guard := &al.Guard{
		Identity: al.Identity{Subject: "owner", Host: "local", Operation: "batch"},
		Store:    h.DB, Providers: map[string]al.Provider{"fixture.mark@1.0.0": provider},
		// Both identities would satisfy the fixture policy. The run itself must
		// reject a different identity before a second business key can be issued.
		Policy:   func(context.Context, al.Request) al.Decision { return al.Allow },
		Describe: func(_ al.Spec, in al.Inputs) (al.Terms, error) { return al.Terms{Resource: in["id"].(string)}, nil },
	}
	return h, provider, guard
}

func TestMappedEffectRestart(t *testing.T) {
	if dir := os.Getenv(pageCrashEnv); dir != "" {
		h, provider, g := openPage(t, dir, true)
		p := mappedPage(t, provider, "1.0.0")
		r, err := h.Start("batch", p, 2, 4)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			r, err = h.Tick(t.Context(), r.ID, r.Revision, p, pageSource, al.Limits{Guard: g})
			if err != nil {
				t.Fatal(err)
			}
		}
		t.Fatalf("second page did not crash: %+v", r)
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMappedEffectRestart$")
	child.Env = []string{pageCrashEnv + "=" + dir}
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != pageCrashCode {
		t.Fatalf("wrong child exit: %v\n%s", err, output)
	}

	h, provider, g := openPage(t, dir, false)
	p := mappedPage(t, provider, "1.0.0")
	r, err := h.Get("batch")
	if err != nil || r.Hash != p.Hash() || r.Status != process.Running || r.Offset != 1 || r.Cursor != "first" || len(r.Results) != 1 || r.Remaining != 2 {
		t.Fatal(r, err)
	}
	initial := []string{"inspect P", "apply P", "inspect A", "apply A", "inspect B", "apply B"}
	provider.check(t, initial...)
	h.Clock.(*pageClock).now = r.LeaseUntil
	deny := func(t *testing.T, plan *al.Plan, l al.Limits, want al.Code) {
		t.Helper()
		reads := 0
		_, err := h.Tick(t.Context(), r.ID, r.Revision, plan, func(ctx context.Context, i int, c string) (al.Inputs, string, error) {
			reads++
			return pageSource(ctx, i, c)
		}, l)
		if !al.Is(err, want) || reads != 0 {
			t.Fatalf("expected %s before reading input, got %v after %d reads", want, err, reads)
		}
		if after, err := h.Get(r.ID); err != nil || !reflect.DeepEqual(after, r) {
			t.Fatal("rejected resume changed state", after, err)
		}
		provider.check(t, initial...)
	}
	deny(t, mappedPage(t, provider, "2.0.0"), al.Limits{Guard: g}, al.Version)
	for _, field := range []string{"owner", "host", "operation", "simulation", "missing"} {
		t.Run(field, func(t *testing.T) {
			changed := *g
			l := al.Limits{Guard: &changed}
			switch field {
			case "owner":
				changed.Identity.Subject = "other"
			case "host":
				changed.Identity.Host = "other"
			case "operation":
				changed.Identity.Operation = "other"
			case "simulation":
				l.Simulate = map[string]func(context.Context, al.Inputs) (any, error){}
			case "missing":
				l.Guard = nil
			}
			deny(t, p, l, al.Denied)
		})
	}

	tick := func() {
		t.Helper()
		r, err = h.Tick(t.Context(), r.ID, r.Revision, p, pageSource, al.Limits{Guard: g})
		if err != nil {
			t.Fatal(err)
		}
	}
	tick()
	if r.Status != process.Reconciling || r.Error != al.Unknown || r.Offset != 1 || r.Cursor != "first" || len(r.Results) != 1 || r.Remaining != 1 {
		t.Fatalf("unconfirmed receipt did not stop the page: %+v", r)
	}
	retry := []string{"inspect A", "inspect B", "lookup B"}
	waiting := append(initial, retry...)
	provider.check(t, waiting...)
	if _, err = h.Tick(t.Context(), r.ID, r.Revision, p, pageSource, al.Limits{Guard: g}); !al.Is(err, al.Conflict) {
		t.Fatal("implicit reconciliation", err)
	}
	r, err = h.Control(r.ID, r.Revision, process.Queued)
	if err != nil {
		t.Fatal(err)
	}
	provider.hideReceipt = false
	tick()
	if r.Status != process.Succeeded || r.Offset != 2 || r.Cursor != "last" || len(r.Results) != 2 || r.Remaining != 0 || r.Hash != p.Hash() {
		t.Fatal(r)
	}
	if _, err = h.Tick(t.Context(), r.ID, r.Revision, p, pageSource, al.Limits{Guard: g}); !al.Is(err, al.Conflict) {
		t.Fatal("terminal replay", err)
	}
	provider.check(t, append(append(waiting, retry...), "inspect C", "apply C", "inspect D")...)
	want := []string{
		`{"items":[{"id":"P","value":{"marked":"P"}}]}`,
		`{"items":[{"id":"A","value":{"marked":"A"}},{"id":"B","value":{"marked":"B"}},{"id":"C","value":{"marked":"C"}},{"id":"D","error":"invalid_input"}]}`,
	}
	for i, w := range want {
		got, err := al.Decode(r.Results[i])
		expected, e := al.Decode([]byte(w))
		if err != nil || e != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("page %d: got %s, want %s", i, r.Results[i], w)
		}
	}
}

// Legacy snapshots had no guard binding. A new host can read them and
// continue pure work. A previously attempted write may already be committed
// under a different key, so a new identity cannot take ownership by retrying.
func TestLegacyPageOwnership(t *testing.T) {
	for _, tc := range []struct {
		name             string
		write, attempted bool
	}{
		{"pure", false, true}, {"fresh", true, false}, {"unbound_prior_attempt", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, provider, g := openPage(t, t.TempDir(), true)
			provider.crash = false
			p := mappedPage(t, provider, "1.0.0")
			if !tc.write {
				pure := al.New("echo", al.Ports{"rows": al.Records})
				pure.Outputs["items"] = al.Ref("inputs.rows")
				var registry al.Registry
				var err error
				p, err = al.Compile(registry.Snapshot(), pure)
				if err != nil {
					t.Fatal(err)
				}
			}
			original := process.Run{ID: "legacy", Hash: p.Hash(), Status: process.Queued, Total: 1, Revision: 1, Remaining: 2}
			if tc.attempted {
				original.Status = process.Running
				original.LeaseUntil = h.Clock.Now().Add(-time.Second)
				original.Revision++
				original.Remaining--
			}
			raw, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			if err = h.DB.Update(func(s *al.State) error { s.Data["run/legacy"] = raw; return nil }); err != nil {
				t.Fatal(err)
			}
			r, err := h.Get("legacy")
			if err != nil || r.ID != original.ID || r.Hash != original.Hash || r.Status != original.Status {
				t.Fatal(r, err)
			}
			reads := 0
			source := func(ctx context.Context, i int, c string) (al.Inputs, string, error) {
				reads++
				return pageSource(ctx, i, c)
			}
			got, err := h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{Guard: g})
			if tc.attempted && tc.write {
				if !al.Is(err, al.Conflict) || reads != 0 {
					t.Fatal("ambiguous legacy run resumed", got, reads, err)
				}
				if after, err := h.Get(r.ID); err != nil || !reflect.DeepEqual(after, r) {
					t.Fatal("legacy run changed", after, err)
				}
				return
			}
			if err != nil || got.Status != process.Succeeded || reads != 1 || len(got.Results) != 1 {
				t.Fatal(got, reads, err)
			}
		})
	}
}
