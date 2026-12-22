// A local HTTPS server observes an exported action formula in independent
// processes. No external authority or assistant state is used.
package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func assert(ok bool, message string) {
	if !ok {
		panic(message)
	}
}
func read(dir, name string) []byte {
	data, err := os.ReadFile(filepath.Join(dir, name))
	check(err)
	return data
}

type fixture struct {
	Gets    []webdata.HTTPGet
	Post    webdata.HTTPPost
	Replies []webdata.HTTPReply
}

func load(dir string) fixture {
	var f fixture
	check(json.Unmarshal(read(dir, "manifest.json"), &f))
	check(json.Unmarshal(read(dir, "replies.json"), &f))
	assert(len(f.Gets) == 4 && len(f.Replies) == 4, "expected four explicit reads")
	return f
}

// The parent terminates one child between receiving the POST and responding.
// The next process must handle a stale read without another delivery.
func child(dir, origin, tmp, id, mode string) {
	cert, err := x509.ParseCertificate(read(tmp, "local.der"))
	check(err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	x509.SetFallbackRoots(roots)
	assert(strings.HasPrefix(origin, "https://127.0.0.1:"), "loopback only")
	f := load(dir)
	input, err := al.Decode(read(dir, "input.json"))
	check(err)
	in := input.(al.Inputs)
	original := in["origin"].(string)
	in["origin"] = origin
	replace := func(url string) string {
		assert(strings.HasPrefix(url, original+"/"), "wrong origin")
		return origin + strings.TrimPrefix(url, original)
	}
	for i := range f.Gets {
		f.Gets[i].URL = replace(f.Gets[i].URL)
	}
	f.Post.URL = replace(f.Post.URL)
	formula := read(dir, "formula.json")
	run := func(options webdata.HTTPActionOptions) webdata.HTTPActionResult {
		registry := std.Registry()
		check(webdata.Register(registry))
		out, err := webdata.RunHTTPAction(context.Background(), registry, formula, in, options)
		check(err)
		return out
	}
	sample := run(webdata.HTTPActionOptions{Gets: f.Gets, Post: f.Post, Replay: f.Replies})
	assert(sample.Delivery == "simulated" && sample.Outputs["verified"] == true, "offline example failed")
	open := al.OpenExistingFileStore
	if mode == "create" {
		open = al.OpenFileStore
	}
	db, err := open(filepath.Join(tmp, id))
	check(err)
	defer db.Close()
	result := run(webdata.HTTPActionOptions{Gets: f.Gets, Post: f.Post, Operation: id, Store: db,
		Bearer: "loopback-test", PlanHash: sample.PlanHash})
	assert(result.PlanHash == sample.PlanHash && reflect.DeepEqual(result.Steps, sample.Steps), "replayed plan differs")
	check(json.NewEncoder(os.Stdout).Encode(result))
}

func main() {
	assert(os.Getenv("GODEBUG") == "x509usefallbackroots=1", "dedicated test process required")
	if len(os.Args) == 6 {
		child(os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5])
		return
	}
	assert(len(os.Args) == 2, "expected export directory")
	dir := os.Args[1]
	f := load(dir)
	tmp, err := os.MkdirTemp("", "receipt-")
	check(err)
	defer os.RemoveAll(tmp)
	var mu sync.Mutex
	var childProcess *os.Process
	var scenario string
	var seen, visible, crash, drop, apply bool
	var calls []string
	var writes int
	var origin string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.RequestURI)
		assert(r.Header.Get("Authorization") == "Bearer loopback-test", "wrong authorization")
		if r.Method == "POST" {
			b, err := io.ReadAll(r.Body)
			check(err)
			payload, err := al.Decode(b)
			check(err)
			assert(r.Header.Get("Content-Type") == "application/json" && origin+r.RequestURI == f.Post.URL &&
				reflect.DeepEqual(payload, f.Post.Body), "wrong write")
			writes++
			assert(writes == 1 && !seen, "duplicate write or wrong principal")
			seen = apply
			if crash {
				check(childProcess.Kill())
				return
			}
			if drop {
				conn, _, err := w.(http.Hijacker).Hijack()
				check(err)
				check(conn.Close())
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
			return
		}
		assert(r.Method == "GET", "unexpected method")
		for i, g := range f.Gets {
			if g.URL == origin+r.RequestURI {
				if i == 2 && seen && visible {
					i++
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(f.Replies[i].Body))
				return
			}
		}
		panic("unapproved resource")
	}))
	defer server.Close()
	check(os.WriteFile(filepath.Join(tmp, "local.der"), server.Certificate().Raw, 0600))
	original, err := al.Decode(read(dir, "input.json"))
	check(err)
	origin = original.(al.Inputs)["origin"].(string)
	binary, err := os.Executable()
	check(err)
	for _, name := range []string{"accepted", "present", "dropped", "absent", "crash"} {
		mu.Lock()
		scenario = name
		seen, visible, drop, crash, apply = name == "present", true, name == "dropped", name == "crash", name != "absent"
		writes = 0
		mu.Unlock()
		for round := 0; round < 3; round++ {
			mode := "resume"
			if round == 0 {
				mode = "create"
			}
			mu.Lock()
			calls = nil
			if round > 0 {
				crash = false
				drop = false
				visible = round != 1
			}
			killed := crash
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			cmd := exec.CommandContext(ctx, binary, dir, server.URL, tmp, scenario, mode)
			var out, stderr bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &stderr
			check(cmd.Start())
			childProcess = cmd.Process
			mu.Unlock()
			err = cmd.Wait()
			cancel()
			mu.Lock()
			want := []string{}
			for i, g := range f.Gets {
				if i == 3 && round == 0 && name != "present" {
					want = append(want, "POST "+strings.TrimPrefix(f.Post.URL, origin))
				}
				if i == 3 && killed {
					break
				}
				want = append(want, "GET "+strings.TrimPrefix(g.URL, origin))
			}
			assert(reflect.DeepEqual(calls, want), fmt.Sprintf("%s round %d wanted %v got %v: %s", name, round, want, calls, stderr.String()))
			if killed {
				assert(err != nil && writes == 1 && seen, "crash was not observed")
				fmt.Println(name, round, "child stopped after accepting POST, before reply")
			} else {
				if err != nil {
					panic(stderr.String())
				}
				var result webdata.HTTPActionResult
				check(json.Unmarshal(out.Bytes(), &result))
				assert(result.Outputs["verified"] == (seen && visible), "wrong verification result")
				if round == 0 && name == "present" {
					assert(result.Delivery == "skipped", "wrong delivery state")
				}
				fmt.Printf("%s round=%d requests=%d POSTs=%d delivery=%s verified=%t\n", name, round, len(calls), writes, result.Delivery, result.Outputs["verified"])
			}
			mu.Unlock()
		}
	}
}
