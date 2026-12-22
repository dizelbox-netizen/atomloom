package process

import (
	"context"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	fixtureApprovalID    = "fixed-review-run"
	fixtureApprovalOwner = "fixed-test-owner"
	fixtureApprovalHost  = "fixed-test-host"
	fixtureMarkName      = "fixture.mark_fixture"
	fixtureMarkKey       = fixtureMarkName + "@1.0.0"
)

type fixtureApprovalClock struct{ now time.Time }

func (c *fixtureApprovalClock) Now() time.Time { return c.now }
func (c *fixtureApprovalClock) Sleep(context.Context, time.Duration) error {
	return al.Reject(al.Denied)
}

// Test-only provider. It stores one in-memory marker before deliberately
// losing the reply. It has no live adapter, listener or external system.
type fixtureMarkProvider struct {
	key                    string
	apply, lookup, commits int
}

func (p *fixtureMarkProvider) Apply(_ context.Context, key string, input al.Inputs) (al.Receipt, error) {
	p.apply++
	if p.key != "" || input["label"] != "fixture-row" || key == "" {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	p.key = key
	p.commits++
	return al.Receipt{}, al.Reject(al.Unavailable)
}
func (p *fixtureMarkProvider) Lookup(_ context.Context, key string) (al.Receipt, error) {
	p.lookup++
	if key != p.key || key == "" {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	return al.Receipt{Confirmed: true, Value: true}, nil
}

type fixtureApprovalDecision struct {
	owner, host, run, request, plan, action string
	revision                                uint64
	until                                   time.Time
}

// The wrapper is fixture-only. It checks the test host's evidence inside the
// same in-memory transaction as the actual core grant write. A packet from
// the preview is not authority, and this is not an owner-authentication API.
type fixtureApprovalStore struct {
	al.Store
	trusted, submitted fixtureApprovalDecision
	clock              *fixtureApprovalClock
}

func (db fixtureApprovalStore) Update(fn func(*al.State) error) error {
	return db.Store.Update(func(s *al.State) error {
		d := db.submitted
		if d.owner != db.trusted.owner || d.host != db.trusted.host || d.run != db.trusted.run ||
			d.request != db.trusted.request || d.plan != db.trusted.plan || d.action != db.trusted.action ||
			!d.until.Equal(db.trusted.until) || !db.clock.Now().Before(d.until) {
			return al.Reject(al.Denied)
		}
		r, err := read(*s, d.run)
		if err != nil || d.revision != db.trusted.revision || r.Revision != d.revision || r.Hash != d.plan ||
			r.Status != Approval || r.Error != al.Pending {
			return al.Reject(al.Conflict)
		}
		return fn(s)
	})
}

func TestFixtureApprovalLifecycleBoundDecisionAndLookupOnly(t *testing.T) {
	var reg al.Registry
	directCalls := 0
	if err := reg.Register(al.Func{
		Descriptor: al.Spec{Name: fixtureMarkName, Version: "1.0.0", Effect: al.Write,
			Capabilities: []string{fixtureMarkName}, Inputs: al.Ports{"label": al.String}, Output: al.Bool},
		Apply: func(context.Context, al.Inputs) (any, error) {
			directCalls++
			return nil, al.Reject(al.Denied)
		},
	}); err != nil {
		t.Fatal(err)
	}
	f := al.New("fixture-approval-lifecycle", al.Ports{"label": al.String})
	f.Outputs["marked"] = f.Add("mark", fixtureMarkKey, al.Args{"label": al.Ref("inputs.label")})
	if _, err := al.Compile(reg.Snapshot(), f); !al.Is(err, al.Denied) {
		t.Fatal("default compile policy", err)
	}
	plan, err := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	clock := &fixtureApprovalClock{now: time.Unix(100, 0).UTC()}
	db := new(al.Memory)
	provider := new(fixtureMarkProvider)
	host := Host{DB: db, Clock: clock}
	var pending al.Event
	guard := &al.Guard{
		Identity: al.Identity{Subject: fixtureApprovalOwner, Host: fixtureApprovalHost, Operation: "fixed-operation"},
		Store:    db, Providers: map[string]al.Provider{fixtureMarkKey: provider},
		Describe: func(al.Spec, al.Inputs) (al.Terms, error) {
			return al.Terms{Resource: "fixture-row", Revision: "1"}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Subject == fixtureApprovalOwner && q.Host == fixtureApprovalHost && q.Run == fixtureApprovalID &&
				q.Plan == plan.Hash() && q.Atom == fixtureMarkKey && q.Path == "mark.main" {
				return al.Ask
			}
			return al.Deny
		},
		Notify: func(e al.Event) {
			if e.State == "waiting" {
				pending = e
			}
		},
	}
	source := func(context.Context, int, string) (al.Inputs, string, error) {
		return al.Inputs{"label": "fixture-row"}, "one-fixture-row", nil
	}
	run, err := host.Start(fixtureApprovalID, plan, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	tick := func(revision uint64) (Run, error) {
		t.Helper()
		return host.Tick(ctx, fixtureApprovalID, revision, plan, source, al.Limits{Guard: guard, Timeout: time.Second})
	}
	run, err = tick(run.Revision)
	if err != nil || run.Status != Approval || run.Error != al.Pending || run.Revision != 3 ||
		len(pending.RequestID) != 64 || pending.Action != fixtureMarkKey || len(run.Results) != 0 {
		t.Fatal("pending lifecycle", run, err)
	}
	want := fixtureApprovalDecision{
		owner: fixtureApprovalOwner, host: fixtureApprovalHost, run: fixtureApprovalID,
		request: pending.RequestID, plan: plan.Hash(), action: fixtureMarkKey, revision: run.Revision,
		until: clock.Now().Add(time.Minute),
	}
	grant := func(d fixtureApprovalDecision) error {
		return al.Approve(fixtureApprovalStore{Store: db, trusted: want, submitted: d, clock: clock}, d.request, d.until)
	}

	for _, tc := range []struct {
		name   string
		change func(*fixtureApprovalDecision)
		code   al.Code
	}{
		{"wrong owner", func(d *fixtureApprovalDecision) { d.owner = "other-fixture" }, al.Denied},
		{"wrong host", func(d *fixtureApprovalDecision) { d.host = "other-host" }, al.Denied},
		{"wrong run", func(d *fixtureApprovalDecision) { d.run = "other-run" }, al.Denied},
		{"wrong plan", func(d *fixtureApprovalDecision) { d.plan = "other-plan" }, al.Denied},
		{"wrong action", func(d *fixtureApprovalDecision) { d.action = "other-action" }, al.Denied},
		{"extension", func(d *fixtureApprovalDecision) { d.until = d.until.Add(time.Minute) }, al.Denied},
		{"stale revision", func(d *fixtureApprovalDecision) { d.revision-- }, al.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := want
			tc.change(&d)
			if err := grant(d); !al.Is(err, tc.code) {
				t.Fatal(err)
			}
		})
	}
	other := want
	other.request = plan.Hash() // Same identifier shape, but not the observed request.
	if err := grant(other); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	readyTime := clock.now
	clock.now = want.until
	if err := grant(want); !al.Is(err, al.Denied) {
		t.Fatal("expired grant accepted", err)
	}
	clock.now = readyTime
	// With no accepted decision the Run cannot tick from Approval. Even if the
	// trusted host requeues it, the Guard asks again and dispatches nothing.
	if _, err := tick(run.Revision); !al.Is(err, al.Conflict) {
		t.Fatal("approval state advanced", err)
	}
	run, err = host.Control(fixtureApprovalID, run.Revision, Queued)
	if err != nil {
		t.Fatal(err)
	}
	run, err = tick(run.Revision)
	if err != nil || run.Status != Approval || pending.RequestID != want.request {
		t.Fatal("unguarded requeue did not wait again", run, err)
	}
	if err := grant(want); !al.Is(err, al.Conflict) {
		t.Fatal("old decision remained usable after waiting again", err)
	}
	if err := db.View(func(s al.State) error {
		if len(s.Grants) != 0 || len(s.Intents) != 0 || len(s.Spent) != 0 {
			t.Fatal("negative cases changed authority or intents")
		}
		return nil
	}); err != nil || provider.apply != 0 || provider.lookup != 0 || directCalls != 0 {
		t.Fatal("negative cases dispatched", err, provider, directCalls)
	}

	want.revision = run.Revision // Separate test-host review of the current pending revision.
	if err := grant(want); err != nil {
		t.Fatal(err)
	}
	if err := grant(want); !al.Is(err, al.Conflict) {
		t.Fatal("duplicate grant", err)
	}
	run, err = host.Control(fixtureApprovalID, run.Revision, Queued)
	if err != nil {
		t.Fatal(err)
	}
	run, err = tick(run.Revision)
	if err != nil || run.Status != Reconciling || run.Error != al.Unknown || len(run.Results) != 0 ||
		provider.apply != 1 || provider.commits != 1 || provider.lookup != 0 || directCalls != 0 {
		t.Fatal("lost reply not treated as unknown", run, err, provider)
	}
	run, err = host.Control(fixtureApprovalID, run.Revision, Queued)
	if err != nil {
		t.Fatal(err)
	}
	run, err = tick(run.Revision)
	if err != nil || run.Status != Succeeded || run.Error != "" || len(run.Results) != 1 ||
		string(run.Results[0]) != `{"marked":true}` || provider.apply != 1 || provider.commits != 1 ||
		provider.lookup != 1 || directCalls != 0 {
		t.Fatal("reconciliation did not use one lookup", run, err, provider)
	}
	if _, err := tick(run.Revision); !al.Is(err, al.Conflict) {
		t.Fatal("terminal execution replay accepted", err)
	}
	got, err := host.Get(fixtureApprovalID)
	if err != nil || !reflect.DeepEqual(got, run) || provider.apply != 1 || provider.lookup != 1 || provider.commits != 1 {
		t.Fatal("terminal replay modified state or dispatched", err, got, provider)
	}
}
