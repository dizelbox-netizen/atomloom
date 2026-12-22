package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// The parent owns the TLS peer. Each invocation of the test binary below
// creates a new service, transport, process-local revision and writer lock.
type crashHTTPInput struct {
	Directory string
	PeerDER   []byte
	Request   json.RawMessage
	Run       string
}

func runHTTPCrashChild(t *testing.T) {
	var in crashHTTPInput
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(in.PeerDER)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	s := newService()
	s.httpHost = newHTTPHost(in.Directory, roots)
	defer s.httpHost.pool.Close()
	q, err := decodeInputs(in.Request)
	if err != nil {
		t.Fatal(err)
	}
	checked := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if checked["write"] != true || checked["hash"] != q["expect_plan"] {
		t.Fatal("missing reviewed action")
	}
	q["action"], q["request_id"], q["run"] = "http_execute", in.Run, in.Run
	q["input"].(al.Inputs)["revision"] = checked["revision"]
	response := postJSON(t, s, "/v2", q, 200)
	if err = json.NewEncoder(os.Stdout).Encode(response); err != nil {
		t.Fatal(err)
	}
}

// Kill only the child started for this test, after the peer has read the
// complete JSON submission but before it sends any response. A fresh process
// must inspect the remote state even when the POST predicate stays true.
func TestPrivateHTTPProcessCrash(t *testing.T) {
	if os.Getenv("LOOM_HTTP_CRASH_CHILD") == "1" {
		runHTTPCrashChild(t)
		return
	}
	for _, scenario := range []string{"unchanged", "observed"} {
		t.Run(scenario, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Chmod(root, 0700); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "grants")
			if err = initializeHTTP(dir); err != nil {
				t.Fatal(err)
			}

			accepted := make(chan struct{})
			release := make(chan struct{})
			var mu sync.Mutex
			var calls []string
			peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := r.Method + " " + r.RequestURI
				mu.Lock()
				calls = append(calls, call)
				position := len(calls)
				mu.Unlock()
				switch call {
				case "GET /state":
					// The first recovery read still says pending. Only a
					// fresh observation after the guarded step can verify.
					if position == 4 && scenario == "observed" {
						io.WriteString(w, "done")
					} else {
						io.WriteString(w, "pending")
					}
				case "POST /submit":
					body, err := io.ReadAll(r.Body)
					if position != 2 || err != nil || string(body) != `{"next":"done"}` || r.Header.Get("Content-Type") != "application/json" {
						t.Error("invalid or repeated submission")
						http.Error(w, "unexpected", http.StatusBadRequest)
						return
					}
					close(accepted)
					<-release
				default:
					t.Error("unexpected request")
					http.Error(w, "unexpected", http.StatusBadRequest)
				}
			}))
			defer peer.Close()
			defer close(release)

			input := al.Inputs{"state": peer.URL + "/state", "submit": peer.URL + "/submit"}
			doc := al.New("change", al.Ports{"state": al.String, "submit": al.String})
			read := al.Args{"url": al.Ref("inputs.state")}
			before := doc.Add("before", "http.get@1.0.0", read)
			needed := doc.Add("needed", "logic.equal_string@1.0.0", al.Args{"a": before, "b": al.Value("pending")})
			body := al.Inputs{"next": "done"}
			doc.Add("commit", "http.post_json_if@1.0.0", al.Args{"url": al.Ref("inputs.submit"), "body": al.Value(body), "enabled": needed})
			after := doc.Add("after", "http.get@1.0.0", read, "commit")
			doc.Outputs["verified"] = doc.Add("check", "logic.equal_string@1.0.0", al.Args{"a": after, "b": al.Value("done")})
			gets := []any{al.Inputs{"step": "before", "url": input["state"]}, al.Inputs{"step": "after", "url": input["state"]}}
			post := al.Inputs{"step": "commit", "url": input["submit"], "body": body}
			plan := postJSON(t, newService(), "/v2", al.Inputs{"protocol": 2, "request_id": "plan", "action": "http_plan", "document": doc,
				"input": al.Inputs{"input": input, "gets": gets, "post": post}}, 200)["result"].(al.Inputs)
			scope := al.Inputs{"skill": "change", "skill_sha256": strings.Repeat("a", 64), "binding_rev": 1, "version": 1,
				"formula": "change", "hash": plan["plan_sha256"], "input": input}
			key := strings.Repeat("b", 64)
			writeHostFixture(t, filepath.Join(dir, key+".json"), al.Inputs{"scope": scope, "gets": gets, "post": post,
				"operation": "stable-crash-operation", "expires": time.Now().Add(time.Hour).Unix()})
			request, err := json.Marshal(al.Inputs{"protocol": 2, "request_id": "check", "action": "http_check", "key": key,
				"expect_plan": plan["plan_sha256"], "document": doc, "input": al.Inputs{"scope": scope}})
			if err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			child := func(run string) *exec.Cmd {
				t.Helper()
				payload, err := json.Marshal(crashHTTPInput{Directory: dir, PeerDER: peer.Certificate().Raw, Request: request, Run: run})
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(ctx, exe, "-test.run=^TestPrivateHTTPProcessCrash$", "-test.count=1")
				cmd.Dir = root
				cmd.Env = []string{"LOOM_HTTP_CRASH_CHILD=1", "TMPDIR=" + root, "GOENV=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GOTELEMETRY=off"}
				cmd.Stdin = bytes.NewReader(payload)
				return cmd
			}
			first := child("interrupted")
			var output bytes.Buffer
			first.Stdout, first.Stderr = &output, &output
			if err = first.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan error, 1)
			go func() { exited <- first.Wait() }()
			select {
			case <-accepted:
			case err = <-exited:
				t.Fatalf("first host exited before accepting POST: %v %s", err, output.Bytes())
			}
			killErr := first.Process.Kill()
			err = <-exited
			var exit *exec.ExitError
			if killErr != nil || !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || output.Len() != 0 {
				t.Fatalf("expected child termination without a response: %v %v %s", killErr, err, output.Bytes())
			}
			ledger := filepath.Join(dir, "ledger")
			interrupted, err := al.ReadExistingFileStore(ledger)
			if err != nil || len(interrupted.Data) != 1 || len(interrupted.Intents) != 1 {
				t.Fatal("lost durable reservation", err)
			}
			for _, intent := range interrupted.Intents {
				if intent.Status != "intent" || len(intent.Result) != 0 && string(intent.Result) != "null" {
					t.Fatal("submission already acknowledged")
				}
			}

			raw, err := child("recovery").CombinedOutput()
			if err != nil {
				t.Fatalf("recovery failed: %v %s", err, raw)
			}
			var response al.Inputs
			if err = json.NewDecoder(bytes.NewReader(raw)).Decode(&response); err != nil {
				t.Fatal(err, string(raw))
			}
			result, _ := response["result"].(al.Inputs)
			outputs, _ := result["outputs"].(al.Inputs)
			if response["state"] != "completed" || result["run"] != "recovery" || result["delivery"] != "unknown" ||
				outputs["verified"] != (scenario == "observed") {
				t.Fatal("recovery misreported the outcome", response)
			}
			afterRecovery, err := al.ReadExistingFileStore(ledger)
			if err != nil || !reflect.DeepEqual(interrupted, afterRecovery) {
				t.Fatal("recovery rewrote the original intent", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(calls, []string{"GET /state", "POST /submit", "GET /state", "GET /state"}) {
				t.Fatal(calls)
			}
		})
	}
}
