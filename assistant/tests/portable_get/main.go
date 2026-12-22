// A local TLS origin exercises the standalone documents through the public Go API.
// Run in a dedicated process with GODEBUG=x509usefallbackroots=1. No OS trust changes.
package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func read(dir, file string) []byte {
	data, err := os.ReadFile(filepath.Join(dir, file))
	check(err)
	return data
}

func main() {
	if len(os.Args) < 2 || os.Getenv("GODEBUG") != "x509usefallbackroots=1" {
		panic("expected isolated TLS process and exported example directories")
	}
	var hits atomic.Int64
	mux := http.NewServeMux()
	s := httptest.NewTLSServer(mux)
	defer s.Close()
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	x509.SetFallbackRoots(roots)
	for _, dir := range os.Args[1:] {
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
			sequence(dir)
			continue
		}
		doc := read(dir, "formula.json")
		input, err := al.Decode(read(dir, "input.json"))
		check(err)
		in := input.(al.Inputs)
		in["origin"] = s.URL
		body := read(dir, "body.txt")
		expect, err := al.Decode(read(dir, "expected.json"))
		check(err)
		path := string(read(dir, "path.txt"))
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if r.Method != "GET" || r.RequestURI != path || r.Header.Get("Authorization") != "Bearer local-fixture" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		})
		before := hits.Load()
		run := func(o webdata.HTTPOptions) webdata.HTTPResult {
			r := std.Registry()
			check(webdata.Register(r))
			result, err := webdata.RunHTTP(context.Background(), r, doc, in, o)
			check(err)
			return result
		}
		live := run(webdata.HTTPOptions{AllowGET: s.URL + path, Bearer: "local-fixture"})
		offline := run(webdata.HTTPOptions{AllowGET: s.URL + path, Replay: body})
		equal := func(a, b any) bool {
			x, e := json.Marshal(a)
			check(e)
			y, e := json.Marshal(b)
			check(e)
			return string(x) == string(y)
		}
		if hits.Load()-before != 1 || !equal(live.Outputs, expect) || !equal(live, offline) {
			panic("unexpected request count, outputs, execution order or plan hash")
		}
		fmt.Printf("%s GET %s once over TLS, same plan and outputs offline, %d steps, hash %s\n",
			filepath.Base(dir), path, len(live.Steps), live.PlanHash)
	}
}

// Read all grants, including a repeated URL, on a single loopback connection.
// The transport must not retry a request, even when its result is ambiguous.
func sequence(dir string) {
	var manifest struct{ Gets []webdata.HTTPGet }
	var fixture struct{ Replies []webdata.HTTPReply }
	check(json.Unmarshal(read(dir, "manifest.json"), &manifest))
	check(json.Unmarshal(read(dir, "replies.json"), &fixture))
	doc := read(dir, "formula.json")
	input, err := al.Decode(read(dir, "input.json"))
	check(err)
	in := input.(al.Inputs)
	old := in["origin"].(string)
	var mu sync.Mutex
	var calls []string
	var conn string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		i := len(calls)
		if i == 0 {
			conn = r.RemoteAddr
		}
		calls = append(calls, r.RequestURI)
		if i >= len(manifest.Gets) || manifest.Gets[i].URL != "https://"+r.Host+r.RequestURI ||
			r.Method != "GET" || conn != r.RemoteAddr || r.Header.Get("Authorization") != "Bearer local-fixture" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fixture.Replies[i].Body))
	}))
	defer s.Close()
	in["origin"] = s.URL
	for i := range manifest.Gets {
		if !strings.HasPrefix(manifest.Gets[i].URL, old+"/") {
			panic("unexpected origin")
		}
		manifest.Gets[i].URL = s.URL + strings.TrimPrefix(manifest.Gets[i].URL, old)
		fixture.Replies[i].Body = strings.ReplaceAll(fixture.Replies[i].Body, old, s.URL)
	}
	want, err := al.Decode([]byte(strings.ReplaceAll(string(read(dir, "expected.json")), old, s.URL)))
	check(err)
	run := func(token string, replay []webdata.HTTPReply) webdata.HTTPResult {
		r := std.Registry()
		check(webdata.Register(r))
		result, err := webdata.RunHTTPSequence(context.Background(), r, doc, in, webdata.HTTPSequenceOptions{
			Gets: manifest.Gets, Bearer: token, Replay: replay,
		})
		check(err)
		return result
	}
	live := run("local-fixture", nil)
	offline := run("", fixture.Replies)
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != len(manifest.Gets) || !reflect.DeepEqual(live, offline) || !reflect.DeepEqual(live.Outputs, want) {
		panic(fmt.Sprintf("wrong sequence or result: %v, %v, %v", calls, live.Outputs, want))
	}
	fmt.Printf("%s %d GETs over one TLS connection, matching offline replay, %d steps, hash %s\n",
		filepath.Base(dir), len(calls), len(live.Steps), live.PlanHash)
	for i, path := range calls {
		fmt.Println(manifest.Gets[i].Step, "GET", path)
	}
}
