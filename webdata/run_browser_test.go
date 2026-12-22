package webdata

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const browserSource = `loom 1;
formula update_item;
input url: string;
input label: string;
let page = browser.open_page@1.0.0(url = $inputs.url);
let ready = browser.button_ready@1.0.0(url = $steps.page, selector = "#submit", text = $inputs.label);
let send = browser.click_if@1.0.0(url = $steps.page, selector = "#submit", text = $inputs.label, enabled = $steps.ready);
let check = browser.text_matches@1.0.0(url = $steps.page, selector = "#state", text = "Done") after send;
output verified = $steps.check;
output delivery = $steps.send;`

func browserInput() al.Inputs {
	return al.Inputs{"url": "https://example.invalid/items/1", "label": "Submit"}
}

type browserFake func(BrowserCommand) (bool, error)

func (f browserFake) Do(_ context.Context, cmd BrowserCommand) (bool, error) { return f(cmd) }
func browserOptions(t *testing.T, driver BrowserDriver) BrowserOptions {
	t.Helper()
	p, err := PlanBrowser(sequenceRegistry(t), []byte(browserSource), browserInput())
	if err != nil || len(p.Actions) != 4 || len(p.Scope) != 64 || p.Actions[2].Op != "click" || p.Actions[2].Text != "Submit" {
		t.Fatal(p, err)
	}
	return BrowserOptions{Store: &al.Memory{}, Driver: driver, Scope: p.Scope, Operation: "item-1", Authorize: func(context.Context, BrowserAction) error { return nil }}
}

func TestBrowserEvidence(t *testing.T) {
	for _, ready := range []bool{false, true} {
		for _, observed := range []bool{false, true} {
			opts := BrowserOptions{Replay: map[string]bool{"ready": ready, "check": observed}}
			got, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), browserInput(), opts)
			want := "skipped"
			if ready {
				want = "simulated"
			}
			if err != nil || !reflect.DeepEqual(got.Checks, opts.Replay) || got.Mode != "replay" || got.Delivery != want || got.Outputs["verified"] != observed || got.Outputs["delivery"] != want || !reflect.DeepEqual(got.Steps, []string{"page", "ready", "send", "check"}) {
				t.Fatal(got, err)
			}
		}
	}
	for _, replay := range []map[string]bool{{}, {"ready": false}, {"ready": true, "check": true, "send": true}} {
		if _, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), browserInput(), BrowserOptions{Replay: replay}); !al.Is(err, al.Invalid) {
			t.Fatal(err)
		}
	}
}
func TestBrowserPreflight(t *testing.T) {
	for _, edit := range [][2]string{
		{"$steps.check;", "$steps.ready;"}, {"$steps.check;", "true;"}, {" after send", ""},
		{"enabled = $steps.ready", "enabled = true"}, {"#submit", "#other"},
		{"text = $inputs.label", "text = \"Other\""}, {"url = $steps.page", "url = $inputs.url"},
		{"browser.button_ready@1.0.0", "browser.button_ready@2.0.0"}, {"browser.open_page@1.0.0", "http.get@1.0.0"},
	} {
		src := strings.Replace(browserSource, edit[0], edit[1], 1)
		if _, err := PlanBrowser(sequenceRegistry(t), []byte(src), browserInput()); err == nil || src == browserSource {
			t.Fatal(edit)
		}
	}
	for _, url := range []string{"http://example.invalid/", "http://127.0.0.1/", "http://localhost:1234/", "file:///tmp/example", "https://x:y@example.invalid/", "https://example.invalid/a#b"} {
		in := browserInput()
		in["url"] = url
		if _, err := PlanBrowser(sequenceRegistry(t), []byte(browserSource), in); err == nil {
			t.Error(url)
		}
	}
	opts := browserOptions(t, browserFake(func(cmd BrowserCommand) (bool, error) { t.Error("unexpected driver call", cmd); return false, nil }))
	for _, edit := range []func(*BrowserOptions){
		func(o *BrowserOptions) { o.Store = nil }, func(o *BrowserOptions) { o.Operation = "" }, func(o *BrowserOptions) { o.Authorize = nil },
		func(o *BrowserOptions) { o.Driver = nil }, func(o *BrowserOptions) { o.Scope = "other" }, func(o *BrowserOptions) { o.Replay = map[string]bool{} },
	} {
		trial := opts
		edit(&trial)
		if _, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), browserInput(), trial); err == nil {
			t.Fatal("implicit authority")
		}
	}
}
func TestBrowserLostAcknowledgment(t *testing.T) {
	calls := []string{}
	confirmed := false
	opts := browserOptions(t, browserFake(func(cmd BrowserCommand) (bool, error) {
		calls = append(calls, cmd.Op)
		switch cmd.Op {
		case "click":
			return false, errors.New("lost acknowledgment")
		case "matches":
			return confirmed, nil
		}
		return true, nil
	}))
	for _, confirmed = range []bool{false, true} {
		got, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), browserInput(), opts)
		if err != nil || got.Delivery != "unknown" || got.Outputs["verified"] != confirmed || got.Mode != "live" || got.Checks != nil {
			t.Fatal(got, err)
		}
	}
	in := browserInput()
	in["label"] = "Different"
	plan, err := PlanBrowser(sequenceRegistry(t), []byte(browserSource), in)
	if err != nil || plan.Scope == opts.Scope {
		t.Fatal(err)
	}
	opts.Scope = plan.Scope
	if _, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), in, opts); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"open", "button", "click", "matches", "open", "button", "matches"}) {
		t.Fatal(calls)
	}
}
func TestBrowserRevokedAtClick(t *testing.T) {
	calls := 0
	opts := browserOptions(t, browserFake(func(cmd BrowserCommand) (bool, error) { calls++; return true, nil }))
	opts.Authorize = func(ctx context.Context, a BrowserAction) error {
		if a.Op == "click" {
			return errors.New("revoked")
		}
		return nil
	}
	if _, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(browserSource), browserInput(), opts); !al.Is(err, al.Denied) || calls != 2 {
		t.Fatal(err, calls)
	}
}
func TestBrowserSharedRegistry(t *testing.T) {
	base := sequenceRegistry(t)
	before := base.Snapshot().Catalog()
	plan, err := PlanBrowser(base, []byte(browserSource), browserInput())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			want := i%2 == 0
			opts := BrowserOptions{Replay: map[string]bool{"ready": want, "check": !want}}
			got, err := RunBrowser(t.Context(), base, []byte(browserSource), browserInput(), opts)
			if err != nil || got.Scope != plan.Scope || got.Outputs["verified"] != !want || (got.Delivery == "simulated") != want {
				t.Error(got, err)
			}
		})
	}
	wg.Wait()
	if _, err := PlanBrowser(base, []byte("bad document"), browserInput()); err == nil {
		t.Fatal("invalid document accepted")
	}
	if !reflect.DeepEqual(before, base.Snapshot().Catalog()) {
		t.Error("browser operations leaked into the base registry")
	}
}

func TestBrowserConcurrentRecovery(t *testing.T) {
	var clicks atomic.Int32
	opts := browserOptions(t, browserFake(func(cmd BrowserCommand) (bool, error) {
		if cmd.Op == "click" {
			clicks.Add(1)
		}
		return true, nil
	}))
	var wg sync.WaitGroup
	for range 10 {
		r := sequenceRegistry(t)
		wg.Go(func() {
			got, err := RunBrowser(t.Context(), r, []byte(browserSource), browserInput(), opts)
			if err != nil || got.Outputs["verified"] != true {
				t.Error(got, err)
			}
		})
	}
	wg.Wait()
	if clicks.Load() != 1 {
		t.Fatal(clicks.Load())
	}
}
func TestBrowserReadOnly(t *testing.T) {
	src := []byte(`loom 1;
formula observe;
input url: string;
let page = browser.open_page@1.0.0(url = $inputs.url);
let state = browser.text_matches@1.0.0(url = $steps.page, selector = "#answer", text = "OK");
output verified = $steps.state;`)
	got, err := RunBrowser(t.Context(), sequenceRegistry(t), src, al.Inputs{"url": "http://127.0.0.1:1234/"}, BrowserOptions{Replay: map[string]bool{"state": true}})
	if err != nil || got.Outputs["verified"] != true || got.Delivery != "" {
		t.Fatal(got, err)
	}
}

func TestBrowserExplainPureGate(t *testing.T) {
	src := strings.Replace(browserSource, "let send =", "let gate = logic.and@1.0.0(a = $steps.ready, b = false);\nlet send =", 1)
	src = strings.Replace(src, "enabled = $steps.ready", "enabled = $steps.gate", 1)
	opts := BrowserOptions{Replay: map[string]bool{"ready": true, "check": true}}
	got, err := RunBrowser(t.Context(), sequenceRegistry(t), []byte(src), browserInput(), opts)
	if err != nil || got.Delivery != "skipped" || !reflect.DeepEqual(got.Checks, map[string]bool{"ready": true, "gate": false, "check": true}) {
		t.Fatal(got, err)
	}
}
