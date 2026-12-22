package webdata

import (
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// The source lists the second request first. The explicit dependency and
// the computed URL determine the actual execution order.
const sequenceFormula = `loom 1;
formula check_twice;
input base: string;
input item: string;
let key = url.encode_path_segment@1.0.0(segment = $inputs.item);
let target = text.concat@1.0.0(left = $inputs.base, right = $steps.key);
assert after_read when true then http.get@1.0.0(url = $steps.target) after before_read;
let before_read = http.get@1.0.0(url = $steps.target);
let same = logic.equal_string@1.0.0(a = $steps.before_read, b = $steps.after_read);
output before = $steps.before_read;
output after = $steps.after_read;
output same = $steps.same;`

func sequenceRegistry(t *testing.T) *al.Registry {
	t.Helper()
	r := std.Registry()
	if err := Register(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func sequenceFixture(origin string) (al.Inputs, HTTPSequenceOptions) {
	endpoint := origin + "/state/box%2F7"
	return al.Inputs{"base": origin + "/state/", "item": "box/7"},
		HTTPSequenceOptions{Gets: []HTTPGet{{"before_read", endpoint}, {"after_read", endpoint}}}
}

func TestRunHTTPSequenceReread(t *testing.T) {
	const token = "synthetic.read-token"
	var requests, connections atomic.Int64
	closed := make(chan struct{}, 2)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/state/box%2F7" || r.Header.Get("Authorization") != "Bearer "+token ||
			r.Header.Get("Cookie") != "" || r.TLS == nil {
			t.Error("unexpected request")
		}
		w.Header().Set("Set-Cookie", "test=ignored")
		switch requests.Add(1) {
		case 1:
			w.Write([]byte("pending"))
		case 2:
			w.Write([]byte("complete"))
		default:
			t.Error("extra request")
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			connections.Add(1)
		case http.StateClosed:
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	in, opts := sequenceFixture(srv.URL)
	opts.Bearer = token
	got, err := runHTTPProfile(t.Context(), sequenceRegistry(t), []byte(sequenceFormula), in, opts, roots, false)
	if err != nil || got.PlanHash == "" || !reflect.DeepEqual(got.Outputs, al.Inputs{"before": "pending", "after": "complete", "same": false}) ||
		!slices.Equal(got.Steps, []string{"key", "target", "before_read", "after_read", "same"}) || requests.Load() != 2 || connections.Load() != 1 {
		t.Fatal(got, err, requests.Load(), connections.Load())
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("idle connection survived execution")
	}
	opts.Bearer = ""
	opts.Replay = []HTTPReply{{"before_read", "pending"}, {"after_read", "complete"}}
	replay, err := RunHTTPSequence(t.Context(), sequenceRegistry(t), []byte(sequenceFormula), in, opts)
	if err != nil || !reflect.DeepEqual(got, replay) || requests.Load() != 2 || connections.Load() != 1 {
		t.Fatal(replay, err)
	}
	// Even an identical URL on both steps requires two independent permissions.
	if _, err := RunHTTP(t.Context(), sequenceRegistry(t), []byte(sequenceFormula), in, HTTPOptions{AllowGET: opts.Gets[0].URL, Replay: []byte("pending")}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}

func TestRunHTTPSequenceRejectsSubstitution(t *testing.T) {
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write([]byte("first")) })
	for _, tc := range []struct {
		name  string
		alter func(*HTTPSequenceOptions)
		calls int64
	}{
		{"empty", func(o *HTTPSequenceOptions) { o.Gets = nil }, 0},
		{"missing", func(o *HTTPSequenceOptions) { o.Gets = o.Gets[:1] }, 0},
		{"extra", func(o *HTTPSequenceOptions) { o.Gets = append(o.Gets, HTTPGet{"third", base}) }, 0},
		{"over-limit", func(o *HTTPSequenceOptions) { o.Gets = make([]HTTPGet, MaxHTTPGets+1) }, 0},
		{"reordered", func(o *HTTPSequenceOptions) { slices.Reverse(o.Gets) }, 0},
		{"duplicate", func(o *HTTPSequenceOptions) { o.Gets[1].Step = o.Gets[0].Step }, 0},
		{"replaced-step", func(o *HTTPSequenceOptions) { o.Gets[1].Step = "same" }, 0},
		{"mixed-origin", func(o *HTTPSequenceOptions) { o.Gets[1].URL = "https://example.invalid/state/box%2F7" }, 0},
		{"wrong-query", func(o *HTTPSequenceOptions) { o.Gets[0].URL += "?x=1" }, 0},
		{"wrong-second-path", func(o *HTTPSequenceOptions) { o.Gets[1].URL += "/two" }, 1},
		{"bad-replay", func(o *HTTPSequenceOptions) { o.Replay = []HTTPReply{{"after_read", "a"}, {"before_read", "b"}} }, 0},
		{"empty-replay", func(o *HTTPSequenceOptions) { o.Replay = []HTTPReply{} }, 0},
		{"partial-replay", func(o *HTTPSequenceOptions) { o.Replay = []HTTPReply{{"before_read", "a"}} }, 0},
		{"bearer-and-replay", func(o *HTTPSequenceOptions) {
			o.Bearer = "synthetic"
			o.Replay = []HTTPReply{{"before_read", "a"}, {"after_read", "b"}}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := calls.Load()
			in, opts := sequenceFixture(base)
			tc.alter(&opts)
			got, err := runHTTPProfile(t.Context(), sequenceRegistry(t), []byte(sequenceFormula), in, opts, roots, false)
			if err == nil || got.Outputs != nil || got.PlanHash != "" || calls.Load()-start != tc.calls {
				t.Fatal(got, err, calls.Load()-start)
			}
		})
	}
}

func TestRunHTTPSequenceNoRepeatAfterDisconnect(t *testing.T) {
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			// A GET on a reused socket fails after the server received it.
			// A transparent retry would create a third request.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
			return
		}
		w.Write([]byte("value"))
	})
	in, opts := sequenceFixture(base)
	got, err := runHTTPProfile(t.Context(), sequenceRegistry(t), []byte(sequenceFormula), in, opts, roots, false)
	if !al.Is(err, al.Unavailable) || got.Outputs != nil || calls.Load() != 2 {
		t.Fatal(got, err, calls.Load())
	}
}

func TestRunHTTPSequenceStopsOnRedirectAndEcho(t *testing.T) {
	const secret = "synthetic-token"
	for _, mode := range []string{"redirect", "echo", "assert"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int64
			base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch mode {
				case "redirect":
					http.Redirect(w, r, "/elsewhere", http.StatusFound)
				case "echo":
					w.Write([]byte(r.Header.Get("Authorization")))
				case "assert":
					w.Write([]byte("first"))
				}
			})
			in, opts := sequenceFixture(base)
			opts.Bearer = secret
			doc := sequenceFormula
			if mode == "assert" {
				doc = strings.Replace(doc, "when true", "when false", 1)
			}
			got, err := runHTTPProfile(t.Context(), sequenceRegistry(t), []byte(doc), in, opts, roots, false)
			if err == nil || got.Outputs != nil || calls.Load() != 1 || strings.Contains(err.Error(), secret) {
				t.Fatal(got, err, calls.Load())
			}
		})
	}
}
