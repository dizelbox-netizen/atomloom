package main

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const actionSource = `loom 1;
formula finish_job;
input status_url: string;
input finish_url: string;
input payload: object;
let before = http.get@1.0.0(url = $inputs.status_url);
let ready = logic.equal_string@1.0.0(a = $steps.before, b = "pending");
let finish = http.post_json_if@1.0.0(url = $inputs.finish_url, body = $inputs.payload, enabled = $steps.ready);
let after = http.get@1.0.0(url = $inputs.status_url) after finish;
let check = logic.equal_string@1.0.0(a = $steps.after, b = "done");
output verified = $steps.check;`

const actionReplies = `{"schema":1,"replies":[{"step":"before","body":"pending"},{"step":"after","body":"done"}]}`
const actionManifest = `{"schema":1,"gets":[{"step":"before","url":"ORIGIN/jobs/7"},{"step":"after","url":"ORIGIN/jobs/7"}],"post":{"step":"finish","url":"ORIGIN/jobs/7/finish","body":{"state":"done"}}}`

func actionFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func actionArgs(t *testing.T, dir, origin string) []string {
	t.Helper()
	input := `{"status_url":"ORIGIN/jobs/7","finish_url":"ORIGIN/jobs/7/finish","payload":{"state":"done"}}`
	return []string{"run-http-action", actionFile(t, dir, "job.loom", actionSource),
		"--input", actionFile(t, dir, "input.json", strings.ReplaceAll(input, "ORIGIN", origin)),
		"--allow-action", actionFile(t, dir, "allow.json", strings.ReplaceAll(actionManifest, "ORIGIN", origin))}
}

func executeAction(t *testing.T, args []string) webdata.HTTPActionResult {
	t.Helper()
	var out, diag bytes.Buffer
	code := execute(t.Context(), args, &out, &diag)
	var fields map[string]json.RawMessage
	var result webdata.HTTPActionResult
	if code != 0 || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &fields) != nil ||
		len(fields) != 4 || fields["outputs"] == nil || fields["steps"] == nil || fields["delivery"] == nil ||
		fields["plan_sha256"] == nil || json.Unmarshal(out.Bytes(), &result) != nil || !formulaPin(result.PlanHash) {
		t.Fatal("invalid action result", code, diag.String())
	}
	return result
}

func rejectAction(t *testing.T, args []string) {
	t.Helper()
	var out, diag bytes.Buffer
	code := execute(t.Context(), args, &out, &diag)
	if code == 0 || out.Len() != 0 || !json.Valid(diag.Bytes()) || strings.Contains(diag.String(), "private-example") {
		t.Fatal("granted an invalid action or exposed a private value", code)
	}
}

func TestRunHTTPActionReplay(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("replay accessed a network endpoint")
	}))
	defer srv.Close()
	dir := t.TempDir()
	base := actionArgs(t, dir, srv.URL)
	var hash string
	for _, tc := range []struct {
		replies, delivery string
		verified          bool
	}{
		{actionReplies, "simulated", true},
		{strings.Replace(actionReplies, "pending", "done", 1), "skipped", true},
		{strings.Replace(actionReplies, "done", "pending", 1), "simulated", false},
	} {
		args := append(slices.Clone(base), "--replay", actionFile(t, dir, "replies.json", tc.replies))
		got := executeAction(t, args)
		if got.Delivery != tc.delivery || got.Outputs["verified"] != tc.verified ||
			!slices.Equal(got.Steps, []string{"before", "ready", "finish", "after", "check"}) ||
			hash != "" && got.PlanHash != hash {
			t.Fatal(got)
		}
		hash = got.PlanHash
	}
}

func TestRunHTTPActionRejectsImplicitPermissions(t *testing.T) {
	dir := t.TempDir()
	const origin = "https://127.0.0.1:1"
	base := actionArgs(t, dir, origin)
	replay := []string{"--replay", actionFile(t, dir, "replies.json", actionReplies)}
	store := filepath.Join(dir, "ledger")
	live := []string{"--store", store, "--operation", "job-7", "--plan-hash", strings.Repeat("0", 64)}
	for _, extra := range [][]string{
		nil, {"--replay", ""}, {"--operation", "job-7"}, live[:4], live[2:], live,
		{"--store", store, "--plan-hash", live[5]}, {"--replay", replay[1], "--bearer-stdin"},
		{"--input", base[3], "--replay", replay[1]}, {"--allow-action", base[5], "--replay", replay[1]},
		{"--replay", replay[1], "--token", "private-example"}, {"--replay", replay[1], "--replay", replay[1]},
		{"--replay", replay[1], "--operation", "job-7"}, {"--replay", replay[1], "--store", store},
		{"--replay", replay[1], "--plan-hash", live[5]}, append(slices.Clone(live), "--bearer-stdin", "--bearer-stdin"),
	} {
		rejectAction(t, append(slices.Clone(base), extra...))
	}
	// A syntactically valid but untrusted pin must not open a store or send a request.
	if _, err := os.Lstat(store); !os.IsNotExist(err) {
		t.Fatal("rejected invocation initialized a live store")
	}
	manifest := strings.ReplaceAll(actionManifest, "ORIGIN", origin)
	for _, broken := range []string{
		strings.Replace(manifest, `"schema":1`, `"schema":1,"schema":1`, 1),
		strings.Replace(manifest, `"post":`, `"token":"private-example","post":`, 1),
		strings.Replace(manifest, `"step":"before"`, `"step":"after"`, 1),
		strings.Replace(manifest, `"url":`, `"URL":`, 1),
		strings.Replace(manifest, `"step":"finish"`, `"step":"other"`, 1),
		strings.Replace(manifest, `"body":{"state":"done"}`, `"body":null`, 1),
		strings.Replace(manifest, `"state":"done"`, `"state":"private-example"`, 1),
		strings.Replace(manifest, `"body":`, `"header":"private-example","body":`, 1),
		strings.Replace(manifest, `"state":"done"`, `"state":"done","state":"done"`, 1),
		strings.Replace(manifest, "/finish", "/other", 1),
	} {
		args := append(slices.Clone(base), replay...)
		args[5] = actionFile(t, dir, "bad.json", broken)
		rejectAction(t, args)
	}
	for _, broken := range []string{
		`{"schema":1,"replies":[]}`, `{"schema":1,"replies":[{"step":"before","body":"pending"}]}`,
		strings.Replace(actionReplies, `"after"`, `"finish"`, 1),
		strings.Replace(actionReplies, `"body":"done"`, `"body":"done","url":"private-example"`, 1),
	} {
		rejectAction(t, append(slices.Clone(base), "--replay", actionFile(t, dir, "bad.json", broken)))
	}
	for _, profile := range []string{"run-http", "run-http-sequence", "run-text"} {
		args := append(slices.Clone(base), replay...)
		args[0] = profile
		rejectAction(t, args)
	}
}

func TestRunHTTPActionStoreDoesNotReinitialize(t *testing.T) {
	if !eventStoreBuilt {
		t.Skip("file store unavailable")
	}
	for _, missing := range []string{"state.json", "store.lock"} {
		dir := filepath.Join(t.TempDir(), "private")
		store := &httpActionStore{dir: dir}
		if err := store.Update(func(*al.State) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if err := (&httpActionStore{dir: dir}).open(); !al.Is(err, al.Conflict) {
			t.Fatal("concurrent writer accepted", err)
		}
		if err := store.close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, missing)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := (&httpActionStore{dir: dir}).open(); err == nil {
			t.Fatal("recreated an incomplete store")
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("missing file was recreated")
		}
	}
}

// Use a child process so the synthetic TLS root cannot affect other tests.
func TestRunHTTPActionLoopback(t *testing.T) {
	if !eventStoreBuilt {
		t.Skip("file store unavailable")
	}
	if os.Getenv("ATOMLOOM_ACTION_LOOPBACK") != "yes" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(t.Context(), exe, "-test.run=^TestRunHTTPActionLoopback$")
		child.Env = []string{"ATOMLOOM_ACTION_LOOPBACK=yes", "GODEBUG=x509usefallbackroots=1", "TMPDIR=" + t.TempDir()}
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("loopback run: %v\n%s", err, output)
		}
		return
	}

	const token = "synthetic.credential"
	var reads, writes atomic.Int64
	var alreadyDone, loseReply atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.TLS == nil {
			t.Error("missing authorization")
		}
		switch r.Method + " " + r.RequestURI {
		case "GET /jobs/7":
			if reads.Add(1)%2 == 1 && !alreadyDone.Load() {
				io.WriteString(w, "pending")
			} else {
				io.WriteString(w, "done")
			}
		case "POST /jobs/7/finish":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"state":"done"}` || r.Header.Get("Content-Type") != "application/json" {
				t.Error("unexpected payload")
			}
			writes.Add(1)
			if loseReply.Load() {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected request")
		}
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	x509.SetFallbackRoots(roots)
	dir := t.TempDir()
	base := actionArgs(t, dir, srv.URL)
	replay := executeAction(t, append(slices.Clone(base), "--replay", actionFile(t, dir, "replies.json", actionReplies)))
	if reads.Load() != 0 || writes.Load() != 0 {
		t.Fatal("replay accessed the live service")
	}
	store := filepath.Join(dir, "ledger")
	rejectAction(t, append(slices.Clone(base), "--plan-hash", strings.Repeat("0", 64), "--operation", "wrong-plan", "--store", store))
	if reads.Load() != 0 || writes.Load() != 0 {
		t.Fatal("mismatched plan contacted the service")
	}
	for i, label := range []string{"attempted", "unknown", "skipped"} {
		args := append(slices.Clone(base[1:]), "--plan-hash", replay.PlanHash, "--operation", "job-7:"+label, "--store", store, "--bearer-stdin")
		loseReply.Store(label == "unknown")
		for repeat := 0; repeat < 2; repeat++ {
			// The retry always observes pending even if the original action was skipped.
			alreadyDone.Store(label == "skipped" && repeat == 0)
			registry := std.Registry()
			if err := webdata.Register(registry); err != nil {
				t.Fatal(err)
			}
			value, err := runHTTPActionCommand(t.Context(), registry, args, strings.NewReader(token+"\n"))
			got, ok := value.(webdata.HTTPActionResult)
			if err != nil || !ok || got.PlanHash != replay.PlanHash || got.Delivery != label || got.Outputs["verified"] != true ||
				writes.Load() != int64(min(i+1, 2)) || reads.Load() != int64(4*i+2*repeat+2) {
				t.Fatal("delivery or recovery failed", label, repeat, err, got, reads.Load(), writes.Load())
			}
		}
	}
	// A new body approved in both files must still conflict with the same operation ID.
	for _, path := range []string{base[3], base[5]} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		actionFile(t, dir, filepath.Base(path), strings.ReplaceAll(string(content), `"state":"done"`, `"state":"changed"`))
	}
	rejectAction(t, append(slices.Clone(base), "--plan-hash", replay.PlanHash, "--operation", "job-7:attempted", "--store", store))
	if reads.Load() != 12 || writes.Load() != 2 {
		t.Fatal("rebound operation contacted the service")
	}
	data, err := os.ReadFile(filepath.Join(store, "state.json"))
	if err != nil || bytes.Contains(data, []byte(token)) || bytes.Contains(data, []byte(srv.URL)) {
		t.Fatal("store missing or contains request data")
	}
}
