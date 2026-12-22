package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Exercise the editor documents together against two independent loopback
// origins. Chrome can reach only the fixture. The second stage is TLS-only.
func TestActionSequenceChromeRecovery(t *testing.T) {
	if os.Getenv("ATOMLOOM_SEQUENCE_CHROME") != "1" {
		t.Skip("set ATOMLOOM_SEQUENCE_CHROME=1 and ATOMLOOM_LIB to use the isolated Chrome driver")
	}
	python, err := exec.LookPath("python3.14")
	if err != nil {
		t.Fatal(err)
	}
	app, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(os.Getenv("ATOMLOOM_LIB"), "examples/browser_driver/driver.py")
	if !filepath.IsAbs(driver) {
		t.Fatal("absolute ATOMLOOM_LIB required")
	}
	load := func(name string) al.Inputs {
		raw, err := os.ReadFile(filepath.Join(app, "server", name))
		if err != nil {
			t.Fatal(err)
		}
		v, err := al.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	browser := load("browser_examples/review-merge-request.json")
	httpDoc := load("portable/chatzone-ensure-reaction.json")
	const page = "/team/project/-/merge_requests/42"
	const mr = "/api/v4/projects/123/merge_requests/42"
	const account = "/api/v4/user"
	const approved = mr + "/approvals"
	const click = mr + "/approve"
	const html = `<!doctype html><button data-testid="approve-button">Approve</button>
 <output>Pending</output><script>
 document.querySelector("button").onclick = async () => {
   const status = document.querySelector("output");
   status.textContent = "Clicked";
   status.dataset.code = await window.submitFixture();
 };
 </script>`
	var mu sync.Mutex
	var calls []string
	var wrongUser, sent, reacted, lost, revoke bool
	var owner string
	replay := browser["replay"].(al.Inputs)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.RequestURI)
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected browser credentials")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.RequestURI {
		case "GET " + page:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, html)
		case "GET " + account:
			if wrongUser {
				io.WriteString(w, `{"id":18}`)
			} else {
				io.WriteString(w, replay["account"].(string))
			}
		case "GET " + approved:
			if sent {
				io.WriteString(w, replay["approval"].(string))
			} else {
				io.WriteString(w, replay["previous"].(string))
			}
		case "GET " + mr:
			io.WriteString(w, strings.ReplaceAll(replay["before"].(string), "https://code.example.invalid", "http://"+r.Host))
		case "POST " + click:
			body, err := io.ReadAll(io.LimitReader(r.Body, 1024))
			if err != nil || sent || string(body) != `{"sha": "`+strings.Repeat("a", 40)+`"}` {
				t.Error("invalid or duplicate click")
				w.WriteHeader(409)
				return
			}
			sent = true
			w.WriteHeader(204)
		default:
			t.Error("unexpected browser request")
			w.WriteHeader(404)
		}
	}))
	defer web.Close()
	values := browser["sample"].(al.Inputs)
	for k, v := range map[string]string{"page_url": page, "account_url": account, "mr_url": mr, "approvals_url": approved} {
		values[k] = web.URL + v
	}
	port := web.Listener.Addr().(*net.TCPAddr).Port
	wrapper := filepath.Join(t.TempDir(), "driver.py")
	src := fmt.Sprintf("import runpy\nrunpy.run_path(%q)['driver'](%d,%q)\n", filepath.Join(app, "scripts/check-browser-review.py"), port, driver)
	if err := os.WriteFile(wrapper, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	program, err := webdata.LoadBrowserProgram(python, wrapper)
	if err != nil {
		t.Fatal(err)
	}
	chatInput := httpDoc["sample"].(al.Inputs)
	origin := chatInput["origin"].(string)
	post := httpDoc["post"].(al.Inputs)
	path := strings.TrimPrefix(post["url"].(string), origin)
	messages := "/api/v4/posts/" + chatInput["post_id"].(string)
	const me = "/api/v4/users/me"
	reactions := messages + "/reactions"
	bodies := map[string]string{}
	for _, v := range httpDoc["reads"].([]any) {
		row := v.(al.Inputs)
		bodies[row["step"].(string)] = row["body"].(string)
	}
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.RequestURI)
		if !sent || r.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Error("out of order or wrong credential")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.RequestURI {
		case "GET " + me:
			io.WriteString(w, bodies["me"])
		case "GET " + messages:
			io.WriteString(w, bodies["post"])
		case "GET " + reactions:
			if owner == "revoke" {
				revoke = true
			}
			if !reacted {
				io.WriteString(w, bodies["reactions"])
				return
			}
			if !lost {
				lost = true
				w.WriteHeader(503)
				io.WriteString(w, "private fixture")
				return
			}
			io.WriteString(w, bodies["check"])
		case "POST " + path:
			data, _ := io.ReadAll(io.LimitReader(r.Body, 2048))
			v, err := al.Decode(data)
			if err != nil || !reflect.DeepEqual(v, post["body"]) || reacted || revoke {
				t.Error("unexpected or duplicate reaction")
				w.WriteHeader(409)
				return
			}
			reacted = true
			io.WriteString(w, "{}")
		default:
			t.Error("unexpected API request")
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	certs := x509.NewCertPool()
	certs.AddCert(api.Certificate())
	pool := webdata.NewHTTPPool(certs)
	defer pool.Close()
	var gets []webdata.HTTPGet
	for _, v := range httpDoc["reads"].([]any) {
		row := v.(al.Inputs)
		gets = append(gets, webdata.HTTPGet{Step: row["step"].(string), URL: api.URL + strings.TrimPrefix(row["url"].(string), origin)})
	}
	post["url"] = api.URL + path
	chatInput["origin"] = api.URL
	spec, err := json.Marshal(al.Inputs{"schema": 1, "stages": []al.Inputs{
		{"id": "review", "profile": "browser", "document": browser["document"], "input": values},
		{"id": "reaction", "profile": "http-action", "document": httpDoc["document"], "input": chatInput, "gets": gets, "post": post},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := webdata.PlanActionSequence(publicBase(), spec)
	if err != nil || len(p.Stages) != 2 || len(p.Stages[0].Plan.Nodes) != 79 || len(p.Stages[1].Plan.Nodes) != 52 {
		t.Fatal("plan", err)
	}
	ledger := filepath.Join(t.TempDir(), "journal")
	run := func(name string) (webdata.ActionSequenceResult, error) {
		mu.Lock()
		owner = name
		calls = nil
		mu.Unlock()
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		defer cancel()
		store, err := al.OpenFileStore(ledger)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		session := program.NewSession()
		defer session.Close()
		return webdata.RunActionSequence(ctx, publicBase(), spec, webdata.ActionSequenceOptions{Scope: p.Scope, Operation: name, Store: store,
			Access: map[string]webdata.ActionStageAccess{"review": {Revision: "r1", Driver: session, AllowGET: true}, "reaction": {Revision: "r2", Pool: pool, Bearer: "synthetic-token"}},
			Authorize: func(_ context.Context, stage, step string) error {
				mu.Lock()
				defer mu.Unlock()
				if revoke && stage == "review" {
					return errors.New("grant withdrawn")
				}
				return nil
			},
		})
	}
	start := []string{"GET " + page, "GET " + account, "GET " + approved, "GET " + mr}
	end := []string{"GET " + approved, "GET " + mr}
	check := []string{"GET " + me, "GET " + messages, "GET " + reactions}
	expect := func(name string, got webdata.ActionSequenceResult, err error, want []string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		t.Logf("%s verified=%v stopped=%q completed=%d interrupted_delivery=%q err=%v requests=%v", name, got.Verified, got.StoppedAt, len(got.Stages), got.InterruptedDelivery, err, calls)
		if !slices.Equal(calls, want) {
			t.Fatalf("want %v", want)
		}
	}
	wrongUser = true
	got, err := run("wrong-user")
	expect("wrong-user", got, err, slices.Concat(start, end))
	if err != nil || got.Verified || got.StoppedAt != "review" || len(got.Stages) != 1 {
		t.Fatal("wrong user was accepted", err)
	}
	mu.Lock()
	wrongUser = false
	mu.Unlock()
	got, err = run("recover")
	expect("lost confirmation", got, err, slices.Concat(start, []string{"POST " + click}, end, check, []string{"POST " + path, "GET " + reactions}))
	if err == nil || got.Verified || got.StoppedAt != "reaction" || len(got.Stages) != 1 || got.InterruptedDelivery != "attempted" || strings.Contains(err.Error(), "private fixture") {
		t.Fatal("lost response", err, got.InterruptedDelivery)
	}
	got, err = run("recover")
	expect("new session and reopened ledger", got, err, slices.Concat(start, end, check, []string{"GET " + reactions}))
	if err != nil || !got.Verified || len(got.Stages) != 2 || !got.Stages[0].Recheck || got.Stages[1].Outputs["already_present"] != true {
		t.Fatal("recovery", err)
	}
	mu.Lock()
	reacted = false
	mu.Unlock()
	got, err = run("revoke")
	expect("prerequisite revoked before POST", got, err, slices.Concat(start, end, check))
	if !al.Is(err, al.Denied) || got.Verified || got.StoppedAt != "reaction" || len(got.Stages) != 1 {
		t.Fatal("revocation", err)
	}
}
