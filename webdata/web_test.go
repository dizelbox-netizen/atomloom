package webdata

import (
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestReaderAndFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "https://invalid.example/private", 302)
		case "/big":
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			z.Write([]byte(strings.Repeat("x", 1<<21)))
			z.Close()
		default:
			w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()
	c := TestReader(srv.URL, srv.Client().Transport)
	ctx := context.Background()
	if v, e := c.Get(ctx, srv.URL); e != nil || v != "ok" {
		t.Fatal(v, e)
	}
	for _, path := range []string{"/big", "/redirect"} {
		if _, e := c.Get(ctx, srv.URL+path); e == nil {
			t.Fatal(path)
		}
	}
	if _, e := NewReader(map[string]netip.Addr{"https://local": netip.MustParseAddr("127.0.0.1")}).Get(ctx, "https://local"); e == nil {
		t.Fatal("local")
	}
	page := `<section id="feed" data-view="current" data-complete="yes" data-count="0" data-page="1" data-pages="1"></section>`
	if _, e := Feed(page, 1, 1); e != nil {
		t.Fatal(e)
	}
	for _, x := range []string{"login", strings.ReplaceAll(page, "current", "archive"), strings.ReplaceAll(page, "yes", "no"), strings.ReplaceAll(page, "section", "div"), strings.ReplaceAll(page, `"0"`, `"1"`)} {
		if _, e := Feed(x, 1, 1); e == nil {
			t.Fatal("layout")
		}
	}
	v, e := Extract(`<p>One <a href="/a">two</a></p>`)
	if e != nil || v["text"] != "One two" {
		t.Fatal(v, e)
	}
}
