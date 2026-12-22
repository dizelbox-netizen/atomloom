package kirovhouses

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
	"golang.org/x/net/html"
)

const mirFixture = `<!doctype html><script type="application/ld+json">{"@type":"Product","name":"Продажа дома (синтетический пример), купить","description":"Вымышленное описание","image":["https://media.mirkvartir.me/custom/synthetic-fixture.jpg","https://example.test/wrong.jpg"],"offers":{"price":1234000,"priceCurrency":"RUB","url":"https://dom.mirkvartir.ru/900000101/","availability":"https://schema.org/InStock","availableAtOrFrom":{"address":{"streetAddress":"Вымышленный адрес","addressRegion":"Кировская область"},"geo":{"latitude":58.720002,"longitude":49.555002}}}}</script>`

func TestMirCatalogKeepsOnlyScopedPublicCards(t *testing.T) {
	local := `<h1>Купить дом в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article><article><a href="https://dom.mirkvartir.ru/999999999/">Дом</a><a>Другой район</a></article>`
	calls := 0
	got, e := collectMir(context.Background(), func(_ context.Context, p string) ([]byte, error) {
		calls++
		if p == mirPage(1) {
			return []byte(local), nil
		}
		if p == "/900000101/" {
			return []byte(mirFixture), nil
		}
		t.Fatalf("unexpected path %s", p)
		return nil, nil
	}, func(context.Context) error { return nil })
	if e != nil || calls != 2 || len(got["rows"].([]any)) != 1 {
		t.Fatal(got, e, calls)
	}
	row := got["rows"].([]any)[0].(al.Inputs)
	if row["id"] != "mirkvartir:900000101" || row["price_rub"] != int64(1234000) || len(row["photos"].([]any)) != 1 {
		t.Fatal(row)
	}
	if out, e := parseMirCard("/900000101/", []byte(strings.Replace(mirFixture, "58.720002", "58.600000", 1))); e != nil || out == nil || out["lat_e6"] != int64(58600000) {
		t.Fatal(out, e)
	}
}

func TestMirActualPublicHTML(t *testing.T) {
	dir := os.Getenv("KIROV_PUBLIC_MARKUP")
	if dir == "" {
		t.Skip("no local documentation capture")
	}
	load := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.HasPrefix(b, []byte{31, 139}) {
			z, e := gzip.NewReader(bytes.NewReader(b))
			if e != nil {
				t.Fatal(e)
			}
			defer z.Close()
			b, e = io.ReadAll(z)
			if e != nil {
				t.Fatal(e)
			}
		}
		return b
	}
	paths, next, e := parseMirSearch(load("mir-list.html"), 1)
	if e != nil || len(paths) == 0 || !next {
		t.Fatal(len(paths), next, e)
	}
	body := load("mir-card.html")
	row, e := parseMirCard(savedMirCardPath(t, body), body)
	if e != nil || row == nil || row["price_rub"] != int64(4500000) || len(row["photos"].([]any)) != 8 {
		t.Fatal(row, e)
	}
	t.Logf("real second catalogue: %d candidate links on page one; one distinct house with known coordinates, price and 8 photo links", len(paths))
}

// The opt-in saved fixture supplies its own canonical card identity.
// No externally captured identity is needed by the default synthetic tests.
func savedMirCardPath(t *testing.T, body []byte) string {
	t.Helper()
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		t.Fatal("invalid saved card markup")
	}
	paths := make(map[string]bool)
	walk(root, func(n *html.Node) {
		if n.Data != "script" || attr(n, "type") != "application/ld+json" || n.FirstChild == nil {
			return
		}
		product, err := mirDecode([]byte(n.FirstChild.Data), mirCardRules["fields"].(al.Inputs))
		if err != nil || product.Type != "Product" || !strings.HasPrefix(product.Offer.URL, mirOrigin) {
			return
		}
		path := strings.TrimPrefix(product.Offer.URL, mirOrigin)
		if mirCardPath.MatchString(path) {
			paths[path] = true
		}
	})
	if len(paths) != 1 {
		t.Fatal("saved card must identify exactly one canonical product path")
	}
	for path := range paths {
		return path
	}
	return ""
}
