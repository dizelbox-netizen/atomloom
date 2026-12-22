package connectors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONEndpointRequiresGuardAndNeverFollowsRedirect(t *testing.T) {
	var reads, redirects atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data":
			reads.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"value\":7}"))
		case "/jump":
			http.Redirect(w, r, "/destination", http.StatusTemporaryRedirect)
		case "/destination":
			redirects.Add(1)
		}
	}))
	defer server.Close()
	r := new(al.Registry)
	for _, item := range []struct{ atom, path string }{{"host.data", "/data"}, {"host.redirect", "/jump"}} {
		b := JSONEndpoint{Name: item.atom, Version: "1.0.0", URL: server.URL + item.path, Output: al.Object, Transport: server.Client().Transport}
		resource, err := b.Register(r)
		if err != nil {
			t.Fatal(err)
		}
		c := al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}
		ctx := context.Background()
		if _, err := c.Invoke(ctx, item.atom+"@1.0.0", al.Inputs{}, al.Limits{}); !al.Is(err, al.Denied) {
			t.Fatalf("read without guard: %v", err)
		}
		guard := &al.Guard{Identity: al.Identity{Subject: "operator", Host: "test", Run: "1", Operation: "read"}, Describe: func(al.Spec, al.Inputs) (al.Terms, error) { return resource, nil },
			Policy: func(_ context.Context, q al.Request) al.Decision {
				if q.Resource != resource.Resource || q.Atom != item.atom+"@1.0.0" {
					return al.Deny
				}
				return al.Allow
			}}
		o, err := c.Invoke(ctx, item.atom+"@1.0.0", al.Inputs{}, al.Limits{Guard: guard})
		if item.path == "/data" && (err != nil || o.(al.Inputs)["value"] != int64(7)) {
			t.Fatal(o, err)
		}
		if item.path == "/jump" && !al.Is(err, al.Unavailable) {
			t.Fatal(err)
		}
	}
	if reads.Load() != 1 || redirects.Load() != 0 {
		t.Fatal(reads.Load(), redirects.Load())
	}
}
