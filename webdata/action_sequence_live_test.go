//go:build darwin || linux || freebsd

package webdata

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// The browser and HTTP profiles are ordinary documents. The second write
// requires both a fresh read of its own service and the first stage's proof.
func liveSequenceSpec(t *testing.T, origin string) []byte {
	t.Helper()
	review, err := textdsl.Parse([]byte(browserSource))
	if err != nil {
		t.Fatal(err)
	}
	page := browserInput()
	page["url"] = origin + "/item"
	input, action := actionExample(origin)
	input["confirmed"] = true
	notify := al.New("notify", al.Ports{"state": al.String, "action": al.String, "target": al.String, "confirmed": al.Bool})
	state := al.Args{"url": al.Ref("inputs.state")}
	before := notify.Add("before", "http.get@1.0.0", state)
	needed := notify.Add("needed", "logic.equal_string@1.0.0", al.Args{"a": before, "b": al.Value("pending")})
	enabled := notify.Add("enabled", "logic.and@1.0.0", al.Args{"a": needed, "b": al.Ref("inputs.confirmed")})
	notify.Outputs["status"] = notify.Add("commit", "http.post_json_if@1.0.0",
		al.Args{"url": al.Ref("inputs.action"), "body": al.Value(action.Post.Body), "enabled": enabled})
	after := notify.Add("after", "http.get@1.0.0", state, "commit")
	notify.Outputs["verified"] = notify.Add("check", "logic.equal_string@1.0.0", al.Args{"a": after, "b": al.Ref("inputs.target")})
	spec, err := json.Marshal(al.Inputs{"schema": 1, "stages": []al.Inputs{
		{"id": "review", "profile": "browser", "document": review, "input": page},
		{"id": "notify", "profile": "http-action", "document": notify, "input": input,
			"bind": al.Inputs{"confirmed": al.Inputs{"stage": "review", "output": "verified"}},
			"gets": action.Gets, "post": action.Post},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

type sequenceTrace struct {
	mu    sync.Mutex
	calls []string
}

func (s *sequenceTrace) add(op string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, op)
}

func (s *sequenceTrace) expect(t *testing.T, want string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.calls, strings.Fields(want)) {
		t.Fatalf("effects = %v, want %s", s.calls, want)
	}
}

func TestActionSequenceLostHTTPReplyAndReopen(t *testing.T) {
	var trace sequenceTrace
	var clicks, posts, reads atomic.Int32
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		trace.add(r.Method)
		if r.TLS == nil || r.Header.Get("Authorization") != "Bearer synthetic-notify" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected transport or credentials")
		}
		switch r.Method + " " + r.RequestURI {
		case "GET /state":
			// The write is durable but not visible on the first post-check.
			// Even the next pre-read still says "pending", so the ledger,
			// not the condition in the formula, must prevent a second POST.
			if reads.Add(1) >= 4 && posts.Load() == 1 {
				io.WriteString(w, "done")
			} else {
				io.WriteString(w, "pending")
			}
		case "POST /submit":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"next":"done"}` || r.Header.Get("Content-Type") != "application/json" {
				t.Error("unexpected write")
			}
			if posts.Add(1) != 1 {
				t.Error("repeated POST")
			}
			// Commit before disconnecting. Never send even a status line.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
		default:
			t.Error("unexpected endpoint")
		}
	})
	spec := liveSequenceSpec(t, base)
	plan, err := PlanActionSequence(sequenceRegistry(t), spec)
	if err != nil || len(plan.Scope) != 64 {
		t.Fatal(plan, err)
	}
	dir := filepath.Join(t.TempDir(), "ledger")
	open := al.OpenFileStore
	run := func(confirmed bool) ActionSequenceResult {
		t.Helper()
		db, err := open(dir)
		if err != nil {
			t.Fatal(err)
		}
		open = al.OpenExistingFileStore
		defer db.Close()
		pool := NewHTTPPool(roots)
		defer pool.Close()
		driver := browserFake(func(cmd BrowserCommand) (bool, error) {
			trace.add(cmd.Op)
			if cmd.URL != base+"/item" {
				t.Error("wrong page", cmd)
			}
			if cmd.Op == "click" && clicks.Add(1) != 1 {
				t.Error("repeated click")
			}
			return cmd.Op != "matches" || confirmed, nil
		})
		opts := ActionSequenceOptions{Operation: "work-17", Scope: plan.Scope, Store: db,
			Access: map[string]ActionStageAccess{
				"review": {Revision: "review1", Driver: driver},
				"notify": {Revision: "notify1", Pool: pool, Bearer: "synthetic-notify"},
			},
			Authorize: func(context.Context, string, string) error { return nil }}
		got, err := RunActionSequence(t.Context(), sequenceRegistry(t), spec, opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Stages) == 0 || got.Stages[0].ID != "review" || got.Stages[0].Profile != "browser" ||
			got.Stages[0].Delivery != "attempted" || got.Stages[0].Outputs["verified"] != confirmed ||
			!slices.Equal(got.Stages[0].Steps, []string{"page", "ready", "send", "check"}) {
			t.Fatal(got)
		}
		return got
	}
	first := run(true)
	if first.Verified || len(first.Stages) != 2 || first.Stages[1].ID != "notify" ||
		first.Stages[1].Profile != "http-action" || first.Stages[1].Delivery != "unknown" ||
		first.Stages[1].Outputs["verified"] != false || first.Stages[1].Outputs["status"] != "unknown" {
		t.Fatal(first)
	}
	const initial = "open button click matches GET POST GET"
	trace.expect(t, initial)
	// A previous success cannot stand in for a fresh browser observation.
	stopped := run(false)
	if stopped.Verified || len(stopped.Stages) != 1 {
		t.Fatal(stopped)
	}
	const recheck = " open button matches"
	trace.expect(t, initial+recheck)
	last := run(true)
	if !last.Verified || len(last.Stages) != 2 || last.Stages[1].Delivery != "unknown" ||
		last.Stages[1].Outputs["verified"] != true || last.Stages[1].Outputs["status"] != "unknown" ||
		!slices.Equal(last.Stages[1].Steps, []string{"before", "needed", "enabled", "commit", "after", "check"}) {
		t.Fatal(last)
	}
	for i, stage := range last.Stages {
		if len(stage.PlanHash) != 64 || stage.PlanHash != first.Stages[i].PlanHash {
			t.Fatal("stage plan changed on restart", stage)
		}
	}
	trace.expect(t, initial+recheck+recheck+" GET GET")
	if clicks.Load() != 1 || posts.Load() != 1 || reads.Load() != 4 {
		t.Fatal(clicks.Load(), posts.Load(), reads.Load())
	}
}

func TestActionSequenceStopsBeforeUnauthorizedEffects(t *testing.T) {
	for _, tc := range []struct{ name, denyStage, denyStep, want string }{
		{"unverified", "", "", "open button click matches"},
		{"later-stage-preflight", "notify", "", ""},
		{"revoked-at-click", "review", "send", "open button"},
		{"revoked-at-post", "notify", "commit", "open button click matches GET"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var trace sequenceTrace
			base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
				trace.add(r.Method)
				if r.Method != "GET" || r.RequestURI != "/state" {
					t.Error("unauthorized HTTP effect")
				}
				io.WriteString(w, "pending")
			})
			pool := NewHTTPPool(roots)
			defer pool.Close()
			registry := sequenceRegistry(t)
			spec := liveSequenceSpec(t, base)
			plan, err := PlanActionSequence(registry, spec)
			if err != nil {
				t.Fatal(err)
			}
			driver := browserFake(func(cmd BrowserCommand) (bool, error) {
				trace.add(cmd.Op)
				return cmd.Op != "matches" || tc.denyStage != "", nil
			})
			var revoked atomic.Bool
			opts := ActionSequenceOptions{Operation: "work-19", Scope: plan.Scope, Store: &al.Memory{},
				Access: map[string]ActionStageAccess{
					"review": {Revision: "review1", Driver: driver},
					"notify": {Revision: "notify1", Pool: pool},
				},
				Authorize: func(_ context.Context, stage, step string) error {
					if stage == tc.denyStage && step == tc.denyStep {
						revoked.Store(true)
						return al.Reject(al.Denied)
					}
					return nil
				}}
			got, err := RunActionSequence(t.Context(), registry, spec, opts)
			trace.expect(t, tc.want)
			if got.Verified {
				t.Fatal("unverified sequence succeeded")
			}
			if tc.denyStage == "" {
				if err != nil || len(got.Stages) != 1 || got.Stages[0].Outputs["verified"] != false {
					t.Fatal(got, err)
				}
			} else if !revoked.Load() || !al.Is(err, al.Denied) {
				t.Fatal("revocation not enforced", got, err)
			}
		})
	}
}
