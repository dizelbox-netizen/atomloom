package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

// Compile the checked-in documents. Keep the expected outputs independent
// of what the execution being tested happens to return.
func scenarioFixture(t *testing.T, name string) (*al.Plan, al.Inputs, al.Inputs) {
	t.Helper()
	p, in, err := compile(name)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := read(name, "expected")
	if err != nil {
		t.Fatal(err)
	}
	want, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p, in, want.(al.Inputs)
}

func TestScenarioLogWindow(t *testing.T) {
	p, _, alert := scenarioFixture(t, "log-watch")
	event := func(id string, at, received int) string {
		return fmt.Sprintf("{\"id\":%q,\"at\":%d,\"received\":%d,\"service\":\"sample\",\"signature\":\"timeout\"}\n", id, at, received)
	}
	two := event("a", 100, 100) + event("b", 200, 200)
	third := event("c", 250, 250)
	late := event("c", 250, 301)
	for _, tc := range []struct {
		name, text string
		end        int64
		triggered  bool
	}{
		{"valid_empty", "", 300, false},
		{"below_threshold", two, 300, false},
		{"duplicate_id", two + event("a", 250, 250), 300, false},
		{"other_service", two + strings.Replace(third, "sample", "other", 1), 300, false},
		{"other_signature", two + strings.Replace(third, "timeout", "other", 1), 300, false},
		{"lower_excluded", two + event("c", 0, 1), 300, false},
		{"inside_lower", two + event("c", 1, 1), 300, true},
		{"upper_included", two + event("c", 300, 300), 300, true},
		{"not_received", two + late, 300, false},
		{"received_next_window", two + late, 301, true},
		{"one_alert_for_four", two + third + event("d", 270, 270), 300, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.Run(t.Context(), al.Inputs{"text": tc.text, "end": tc.end})
			want := al.Inputs{"alerts": []any{}}
			if tc.triggered {
				want = alert
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, %v, want %#v", got, err, want)
			}
		})
	}
	for _, broken := range []string{"{", "{}", "{\"at\":250,\"received\":\"251\"}"} {
		got, err := p.Run(t.Context(), al.Inputs{"text": two + third + broken, "end": 300})
		if !al.Is(err, al.Invalid) || got != nil {
			t.Fatalf("partial result for a corrupt feed: %#v, %v", got, err)
		}
	}
}

type scenarioClock struct{ now time.Time }

func (c *scenarioClock) Now() time.Time { return c.now }
func (c *scenarioClock) Sleep(ctx context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return ctx.Err()
}

func TestScenarioLogSourceRecovery(t *testing.T) {
	p, in, want := scenarioFixture(t, "log-watch")
	clock := &scenarioClock{time.Unix(300, 0)}
	h := process.Host{DB: &al.Memory{}, Clock: clock}
	r, err := h.Start("logs", p, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	source := func(_ context.Context, offset int, cursor string) (al.Inputs, string, error) {
		calls++
		if offset == 0 && cursor == "" && calls == 1 {
			return in, "good", nil
		}
		if offset != 1 || cursor != "good" {
			t.Fatalf("stale source position %d %q", offset, cursor)
		}
		if calls == 2 {
			return nil, "bad", al.Reject(al.Unavailable)
		}
		return al.Inputs{"text": "", "end": int64(360)}, "recovered", nil
	}
	tick := func() {
		t.Helper()
		r, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
	}
	tick()
	if r.Status != process.Queued || len(r.Results) != 1 {
		t.Fatal(r)
	}
	first, err := al.Decode(r.Results[0])
	if err != nil || !reflect.DeepEqual(first, want) {
		t.Fatal(first, err)
	}
	tick()
	if r.Status != process.Waiting || r.Error != al.Unavailable || r.Offset != 1 || r.Cursor != "good" || len(r.Results) != 1 || !r.Due.After(clock.Now()) {
		t.Fatalf("outage committed a page: %+v", r)
	}
	if _, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{}); !al.Is(err, al.Conflict) || calls != 2 {
		t.Fatal("early retry", err, calls)
	}
	clock.now = r.Due
	tick()
	if r.Status != process.Succeeded || calls != 3 || len(r.Results) != 2 || r.Cursor != "recovered" {
		t.Fatal(r, calls)
	}
	preserved, err := al.Decode(r.Results[0])
	if err != nil || !reflect.DeepEqual(preserved, want) {
		t.Fatal("lost last known result", preserved, err)
	}
	last, err := al.Decode(r.Results[1])
	if err != nil || !reflect.DeepEqual(last, al.Inputs{"alerts": []any{}}) {
		t.Fatal("valid empty recovery", last, err)
	}
}

func TestScenarioStatusDeadline(t *testing.T) {
	p, in, want := scenarioFixture(t, "status-watch")
	// A later observation must not resurrect a terminal status.
	in["rows"] = append(in["rows"].([]any), al.Inputs{"status": "new"})
	if out, err := p.Run(t.Context(), in); err != nil || !reflect.DeepEqual(out, want) {
		t.Fatal(out, err)
	}
	clock := &scenarioClock{time.Unix(600, 0)}
	h := process.Host{DB: &al.Memory{}, Clock: clock}
	r, err := h.Start("status", p, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	deadline := clock.Now().Add(time.Minute)
	r, err = h.Wait(r.ID, r.Revision, clock.Now(), deadline)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	source := func(context.Context, int, string) (al.Inputs, string, error) {
		calls++
		return nil, "uncommitted", al.Reject(al.Unavailable)
	}
	r, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{})
	if err != nil || r.Status != process.Waiting || r.Error != al.Unavailable || !r.Due.Equal(deadline) {
		t.Fatal(r, err)
	}
	clock.now = deadline
	r, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{})
	if err != nil || r.Status != process.Rejected || r.Error != al.Limit || calls != 1 || r.Offset != 0 || r.Cursor != "" || len(r.Results) != 0 {
		t.Fatalf("deadline must win over a due retry: %+v, %v, reads=%d", r, err, calls)
	}
}

func TestScenarioWebDigestPages(t *testing.T) {
	p, in, want := scenarioFixture(t, "web-digest")
	page := in["second"].(string)
	for name, changed := range map[string]string{
		"login":        "<form>Sign in</form>",
		"archive":      strings.Replace(page, "current", "archive", 1),
		"layout":       strings.ReplaceAll(page, "section", "div"),
		"partial":      strings.Replace(page, "yes", "no", 1),
		"missing_page": in["first"].(string),
		"wrong_total":  strings.Replace(page, "data-pages=\"2\"", "data-pages=\"3\"", 1),
	} {
		t.Run(name, func(t *testing.T) {
			in["second"] = changed
			got, err := p.Run(t.Context(), in)
			if !al.Is(err, al.Unavailable) || got != nil {
				t.Fatalf("accepted a partial digest: %#v, %v", got, err)
			}
		})
	}
	in["second"] = page
	if got, err := p.Run(t.Context(), in); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("recovery", got, err)
	}
	for n, key := range []string{"first", "second"} {
		in[key] = fmt.Sprintf("<section id=\"feed\" data-view=\"current\" data-count=\"0\" data-page=\"%d\" data-pages=\"2\" data-complete=\"yes\"></section>", n+1)
	}
	got, err := p.Run(t.Context(), in)
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"items": []any{}}) {
		t.Fatal("valid empty digest", got, err)
	}
}

func TestScenarioApprovalNoWrite(t *testing.T) {
	p, in, _ := scenarioFixture(t, "approval-inbox")
	rows := in["rows"].([]any)
	h := newHost()
	duplicate := al.Inputs{"rows": append(rows, rows[0])}
	if got, err := p.Execute(t.Context(), duplicate, h.limits()); !al.Is(err, al.Conflict) || got != nil || len(h.ledger.results) != 0 {
		t.Fatal("duplicate", got, err)
	}
	rows[0].(al.Inputs)["actor"] = "owner"
	got, err := p.Execute(t.Context(), in, h.limits())
	if err != nil || !reflect.DeepEqual(got["accepted"], []any{}) || got["draft"] != "Review request B" || len(h.ledger.results) != 0 {
		t.Fatal("untrusted actor", got, err)
	}
}

// Hold the first payment between durable intent and the simulated provider.
// The second execution must reconcile instead of submitting another payment.
type heldPayment struct {
	al.Provider
	entered, release chan struct{}
	calls            atomic.Int32
}

func (p *heldPayment) Apply(ctx context.Context, k string, in al.Inputs) (al.Receipt, error) {
	if p.calls.Add(1) == 1 {
		close(p.entered)
		select {
		case <-p.release:
		case <-ctx.Done():
			return al.Receipt{}, ctx.Err()
		}
	}
	return p.Provider.Apply(ctx, k, in)
}

func TestScenarioTicketConcurrentPayment(t *testing.T) {
	p, in, want := scenarioFixture(t, "ticket-watch")
	h := newHost()
	const key = "sample.pay@1.0.0"
	gate := &heldPayment{Provider: h.guard.Providers[key], entered: make(chan struct{}), release: make(chan struct{})}
	h.guard.Providers[key] = gate
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	run := func() (al.Inputs, error) { return p.Execute(ctx, in, h.limits()) }
	if _, err := run(); !al.Is(err, al.Pending) || h.request == "" {
		t.Fatal(err)
	}
	if err := al.Approve(h.guard.Store, h.request, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		value al.Inputs
		err   error
	}
	done := make(chan result, 1)
	go func() { v, e := run(); done <- result{v, e} }()
	select {
	case <-gate.entered:
	case r := <-done:
		t.Fatalf("payment not reached: %+v", r)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	duplicate, err := run()
	close(gate.release)
	first := <-done
	if !al.Is(err, al.Unknown) || duplicate != nil {
		t.Fatalf("in-flight duplicate: %#v, %v", duplicate, err)
	}
	if first.err != nil || !reflect.DeepEqual(first.value, want) {
		t.Fatal(first)
	}
	if replay, err := run(); err != nil || !reflect.DeepEqual(replay, want) {
		t.Fatal("replay", replay, err)
	}
	if gate.calls.Load() != 1 || h.ledger.charge != 1 || len(h.ledger.results) != 3 {
		t.Fatal("duplicate effect", gate.calls.Load(), h.ledger.charge, len(h.ledger.results))
	}
}
