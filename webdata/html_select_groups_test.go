package webdata

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLSelectGroupsPreserveContainers(t *testing.T) {
	source := `<main><article><a href="/outside-div">Ignored</a><div><a href="/one">1</a><article><div><a href="/nested">Nested</a></div></article></div></article><article><span>No links</span></article><article><div><a href="/two">2</a></div></article></main>`
	result, e := htmlSelectGroups(context.Background(), source, "main article", "div > a[href]")
	if e != nil {
		t.Fatal(e)
	}
	rows := result.([]any)
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	want := [][]string{{"/one", "/nested"}, {"/nested"}, {}, {"/two"}}
	for i, row := range rows {
		group := row.(al.Inputs)
		items := group["items"].([]any)
		if group["index"] != int64(i) || len(items) != len(want[i]) {
			t.Fatal(group)
		}
		for j, entry := range items {
			item := entry.(al.Inputs)
			if item["attributes"].(al.Inputs)["href"] != want[i][j] {
				t.Fatal(item)
			}
		}
	}
	isolated, e := htmlSelectGroups(context.Background(), source, "article", "main a[href]")
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range isolated.([]any) {
		if len(row.(al.Inputs)["items"].([]any)) != 0 {
			t.Fatal(row)
		}
	}
	_, e = htmlSelectGroups(context.Background(), "<article>"+strings.Repeat("<a>x</a>", 257)+"</article>", "article", "a")
	if al.CodeOf(e) != al.Limit {
		t.Fatalf("want limit: %v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e = htmlSelectGroups(ctx, source, "article", "a")
	if al.CodeOf(e) != al.Canceled {
		t.Fatalf("want canceled: %v", e)
	}
}

func TestHTMLSelectGroupsOnSavedPublicMarkup(t *testing.T) {
	path := os.Getenv("KIROV_PUBLIC_MARKUP")
	if path == "" {
		t.Skip("no local replay capture")
	}
	b, e := os.ReadFile(filepath.Join(path, "mir-list.html"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.HasPrefix(b, []byte{31, 139}) {
		r, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		b, err = io.ReadAll(io.LimitReader(r, 2<<20+1))
		if err != nil {
			t.Fatal(err)
		}
	}
	var r al.Registry
	if err := Register(&r); err != nil {
		t.Fatal(err)
	}
	v, e := (al.Compiler{Atoms: r.Snapshot()}).Invoke(context.Background(), "html.select_groups@1.0.0",
		al.Inputs{"html": string(b), "group_selector": "article", "descendant_selector": "a[href]"}, al.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	rows := v.([]any)
	if len(rows) < 20 {
		t.Fatalf("only %d groups", len(rows))
	}
	t.Logf("matched %d article groups on saved markup", len(rows))
}
