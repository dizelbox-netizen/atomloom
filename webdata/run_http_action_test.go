package webdata

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

const actionDoc = `loom 1;
formula change;
input state: string;
input action: string;
input target: string;
let before = http.get@1.0.0(url = $inputs.state);
let needed = logic.equal_string@1.0.0(a = $steps.before, b = "pending");
let commit = http.post_json_if@1.0.0(url = $inputs.action, body = {"next":"done"}, enabled = $steps.needed);
let after = http.get@1.0.0(url = $inputs.state) after commit;
let check = logic.equal_string@1.0.0(a = $steps.after, b = $inputs.target);
output verified = $steps.check;
output status = $steps.commit;`

func actionExample(base string) (al.Inputs, HTTPActionOptions) {
	state, submit := base+"/state", base+"/submit"
	return al.Inputs{"state": state, "action": submit, "target": "done"}, HTTPActionOptions{
		Gets:   []HTTPGet{{"before", state}, {"after", state}},
		Post:   HTTPPost{"commit", submit, al.Inputs{"next": "done"}},
		Replay: []HTTPReply{{"before", "pending"}, {"after", "done"}},
	}
}

func TestHTTPActionReplay(t *testing.T) {
	in, o := actionExample("https://example.invalid")
	for _, tc := range []struct {
		before, after, label string
		verified             bool
	}{
		{"pending", "done", "simulated", true}, {"pending", "pending", "simulated", false}, {"done", "done", "skipped", true},
	} {
		o.Replay[0].Body, o.Replay[1].Body = tc.before, tc.after
		r, err := RunHTTPAction(t.Context(), std.Registry(), []byte(actionDoc), in, o)
		if err != nil || r.Delivery != tc.label || r.Outputs["verified"] != tc.verified || r.Outputs["status"] != tc.label ||
			!slices.Equal(r.Steps, []string{"before", "needed", "commit", "after", "check"}) {
			t.Fatal(r, err)
		}
	}
	for _, doc := range []string{
		strings.Replace(actionDoc, "verified = $steps.check", "verified = true", 1),
		strings.Replace(actionDoc, "verified = $steps.check", "verified = $steps.needed", 1),
		strings.Replace(actionDoc, "a = $steps.after, b = $inputs.target);", "a = $steps.before, b = $inputs.target) after after;", 1),
		strings.Replace(actionDoc, " after commit", "", 1),
		strings.Replace(actionDoc, "enabled = $steps.needed", "enabled = true", 1),
		strings.Replace(actionDoc, "let commit =", "attempt commit then", 1),
	} {
		if got, err := RunHTTPAction(t.Context(), std.Registry(), []byte(doc), in, o); err == nil || got.Outputs != nil {
			t.Fatal("accepted invalid verification or order", doc)
		}
	}
	for _, edit := range []func(*HTTPActionOptions){
		func(x *HTTPActionOptions) { x.Store = &al.Memory{} }, func(x *HTTPActionOptions) { x.Bearer = "example" },
		func(x *HTTPActionOptions) { x.Post.URL += "/other" }, func(x *HTTPActionOptions) { x.Post.URL = "https://other.invalid/submit" },
		func(x *HTTPActionOptions) { x.Post.Body = al.Inputs{"next": "other"} }, func(x *HTTPActionOptions) { x.PlanHash = "wrong" },
	} {
		bad := o
		edit(&bad)
		if got, err := RunHTTPAction(t.Context(), std.Registry(), []byte(actionDoc), in, bad); err == nil || got.Outputs != nil {
			t.Fatal("invalid permissions accepted")
		}
	}
}

// Drop the final receipt transaction after a successful POST. The underlying
// journal still has the durable intent, just as after a process interruption.
type lostActionReceipt struct {
	al.Store
	writes int
}

func (s *lostActionReceipt) Update(fn func(*al.State) error) error {
	s.writes++
	if s.writes == 3 {
		return al.Reject(al.Unavailable)
	}
	return s.Store.Update(fn)
}

func TestHTTPActionRecovery(t *testing.T) {
	for _, mode := range []string{"accepted", "unchanged", "disconnect", "lost-receipt", "skipped", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			const bearer = "synthetic-token"
			db := &al.Memory{}
			var gets, posts atomic.Int64
			base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+bearer {
					t.Error("missing authorization")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /state":
					n := gets.Add(1)
					if mode == "skipped" && n <= 2 || mode != "skipped" && mode != "unchanged" && mode != "redirect" && posts.Load() > 0 {
						io.WriteString(w, "done")
					} else {
						io.WriteString(w, "pending")
					}
				case "POST /submit":
					posts.Add(1)
					b, _ := io.ReadAll(r.Body)
					if string(b) != `{"next":"done"}` || r.Header.Get("Content-Type") != "application/json" {
						t.Error("wrong request")
					}
					if err := db.View(func(s al.State) error {
						if len(s.Data) != 1 || len(s.Intents) != 1 {
							t.Error("missing durable reservation")
						}
						for _, v := range s.Intents {
							if v.Status != "intent" {
								t.Error("missing intent")
							}
						}
						return nil
					}); err != nil {
						t.Error(err)
					}
					switch mode {
					case "disconnect":
						c, _, e := w.(http.Hijacker).Hijack()
						if e != nil {
							t.Error(e)
							return
						}
						c.Close()
					case "redirect":
						http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
					default:
						io.WriteString(w, bearer)
					}
				default:
					t.Error("unexpected request or redirect")
				}
			})
			in, o := actionExample(base)
			dry, err := RunHTTPAction(t.Context(), std.Registry(), []byte(actionDoc), in, o)
			if err != nil {
				t.Fatal(err)
			}
			o.Replay = nil
			o.Operation = "stable.id"
			o.Store = db
			o.Bearer = bearer
			o.PlanHash = dry.PlanHash
			if mode == "lost-receipt" {
				o.Store = &lostActionReceipt{Store: db}
			}
			run := func(doc string, in al.Inputs, o HTTPActionOptions) (HTTPActionResult, error) {
				return runHTTPAction(t.Context(), std.Registry(), []byte(doc), in, o, roots)
			}
			result, err := run(actionDoc, in, o)
			if mode == "lost-receipt" {
				if !al.Is(err, al.Unknown) {
					t.Fatal(result, err)
				}
			} else if err != nil || result.Outputs["verified"] != (mode != "unchanged" && mode != "redirect") {
				t.Fatal(result, err)
			}
			o.Store = db
			again, err := run(actionDoc, in, o)
			want := "attempted"
			if mode == "disconnect" || mode == "lost-receipt" {
				want = "unknown"
			}
			if mode == "skipped" {
				want = "skipped"
			}
			if err != nil || again.Delivery != want || again.Outputs["verified"] != (mode != "skipped" && mode != "unchanged" && mode != "redirect") ||
				posts.Load() != map[bool]int64{true: 0, false: 1}[mode == "skipped"] {
				t.Fatal(again, err, posts.Load())
			}
			if err := db.View(func(s al.State) error {
				b, _ := json.Marshal([]any{s, again})
				if bytes.Contains(b, []byte(bearer)) {
					t.Error("credential leaked")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			count := gets.Load() + posts.Load()
			other := o
			other.Post.Body = al.Inputs{"next": "different"}
			if _, err := run(actionDoc, in, other); !al.Is(err, al.Conflict) {
				t.Fatal(err)
			}
			changed := strings.ReplaceAll(actionDoc, "commit", "renamed")
			_, draft := actionExample(base)
			draft.Post.Step = "renamed"
			renamed, err := RunHTTPAction(t.Context(), std.Registry(), []byte(changed), in, draft)
			if err != nil {
				t.Fatal(err)
			}
			other = o
			other.Post.Step = "renamed"
			other.PlanHash = renamed.PlanHash
			if _, err := run(changed, in, other); !al.Is(err, al.Conflict) {
				t.Fatal(err)
			}
			if _, err := run(actionDoc+"\n", in, o); !al.Is(err, al.Conflict) {
				t.Fatal(err)
			}
			in["target"] = "pending"
			if _, err := run(actionDoc, in, o); !al.Is(err, al.Conflict) || gets.Load()+posts.Load() != count {
				t.Fatal("rebound operation touched network", err)
			}
		})
	}
}
