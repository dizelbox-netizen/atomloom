package kirovhouses

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAcquisitionPlansAreRealScopedSteps(t *testing.T) {
	ctx := context.Background()
	specs := documentSpecs()
	authored := AcquisitionFormulae()
	if len(authored) != 4 {
		t.Fatal("missing source plans")
	}
	for i, spec := range specs {
		calls := 0
		var visited []string
		var path, next, body string
		if spec.site == "m2bomber" {
			if spec.phase == "catalog" {
				path, body = district, sampleIndex
			} else {
				path, body = bootstrapCard, sampleCard
			}
		} else if spec.phase == "catalog" {
			path, next, body = mirPage(1), mirOrigin+mirPage(2), `<h1>Купить дом в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article>`
		} else {
			path, body = "/900000101/", mirFixture
		}
		plan, e := spec.compile(func(_ context.Context, got string) ([]byte, error) {
			calls++
			if got != path {
				t.Fatalf("unexpected path %q", got)
			}
			return []byte(body), nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if authored[i].(al.Inputs)["plan_hash"] != plan.Hash() {
			t.Fatal("inspector did not return the real plan")
		}
		if _, e := spec.execute(ctx, plan, "https://unauthorized.invalid"+path, next, nil); !al.Is(e, al.Denied) || calls != 0 {
			t.Fatal(calls, e)
		}
		out, e := spec.execute(ctx, plan, spec.anchor+path, next, func(id string, _, _ int) { visited = append(visited, id) })
		if e != nil || calls != 1 || (spec.site == "mirkvartir" && spec.phase == "card" && len(visited) != 56) || (spec.usesCatalogAtoms() && len(visited) != 17) || (spec.site == "m2bomber" && spec.phase == "card" && len(visited) != 55) || (spec.site == "mirkvartir" && spec.phase == "catalog" && len(visited) != 30) {
			t.Fatal(spec.site, spec.phase, out, calls, visited, e)
		}
		if spec.phase == "catalog" {
			if len(out["paths"].([]any)) != 1 {
				t.Fatal(out)
			}
		} else if out["record"].(al.Inputs)["price_rub"] != int64(1234000) {
			t.Fatal(out)
		}
	}
}

func TestSourceCountersDistinguishDownloadedAndParsed(t *testing.T) {
	extra := "/obj/9000000002/view/house-sell/fixture-district/fixture-house-two"
	index := strings.Replace(sampleIndex, "</div>", `<a class="item-card-long-title" href="`+extra+`">Дом</a></div>`, 1)
	r, e := collect(context.Background(), func(_ context.Context, p string) ([]byte, error) {
		switch p {
		case district:
			return []byte(index), nil
		case bootstrapCard:
			return []byte(sampleCard), nil
		case extra:
			return []byte("<html>unexpected page layout</html>"), nil
		default:
			t.Fatal(p)
			return nil, nil
		}
	}, func(context.Context) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	metrics := r["document_steps"].(al.Inputs)
	if metrics["catalog_fetched"] != int64(1) || metrics["catalog_parsed"] != int64(1) ||
		metrics["card_fetched"] != int64(2) || metrics["card_parsed"] != int64(1) || r["coverage_limited"] != true {
		t.Fatal(r)
	}
}

func TestM2CatalogAtomsMatchPreviousParserOnSavedHTML(t *testing.T) {
	source := []byte(sampleIndex)
	if dir := os.Getenv("KIROV_PUBLIC_MARKUP"); dir != "" {
		var e error
		source, e = os.ReadFile(filepath.Join(dir, "district.html"))
		if e != nil {
			t.Fatal(e)
		}
	}
	expected, next, e := parseSearch(source)
	if e != nil {
		t.Fatal(e)
	}
	spec := documentSpecs()[0]
	plan, e := spec.compile(func(_ context.Context, path string) ([]byte, error) {
		if path != district {
			t.Fatal(path)
		}
		return source, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	got, e := spec.execute(context.Background(), plan, origin+district, "", nil)
	if e != nil || !slices.Equal(stringsResult(got["paths"].([]any)), expected) || got["next_url"] != next {
		t.Fatalf("catalogue parity failed: %v, expected %d matching links", e, len(expected))
	}
}

func TestM2CardAtomsMatchPreviousParser(t *testing.T) {
	sources := map[string][]byte{"fixture": []byte(sampleCard)}
	if dir := os.Getenv("KIROV_PUBLIC_MARKUP"); dir != "" {
		src, e := os.ReadFile(filepath.Join(dir, "card.html"))
		if e != nil {
			t.Fatal(e)
		}
		sources["saved public HTML"] = src
	}
	for name, body := range sources {
		t.Run(name, func(t *testing.T) {
			expected, e := parseCard(bootstrapCard, body)
			if e != nil {
				t.Fatal(e)
			}
			spec := documentSpecs()[1]
			plan, e := spec.compile(func(_ context.Context, path string) ([]byte, error) {
				if path != bootstrapCard {
					t.Fatal(path)
				}
				return body, nil
			})
			if e != nil {
				t.Fatal(e)
			}
			got, e := spec.execute(context.Background(), plan, origin+bootstrapCard, "", nil)
			if e != nil || !reflect.DeepEqual(got["record"], expected) {
				t.Fatalf("card parity: %v, differing fields: %v", e, cardDifferentFields(got["record"], expected))
			}
		})
	}
}

func cardDifferentFields(value any, expected al.Inputs) []string {
	got, _ := value.(al.Inputs)
	var names []string
	for k, v := range expected {
		if !reflect.DeepEqual(got[k], v) {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	return names
}

func TestM2CardFormulaRejectsUnverifiedRecord(t *testing.T) {
	for test, fromTo := range map[string][2]string{
		"wrong canonical": {origin + bootstrapCard, origin + "/other"},
		"wrong region":    {"Кировская область", "Иная область"},
		"zero price":      {"1 234 000", "0"},
	} {
		t.Run(test, func(t *testing.T) {
			body := strings.Replace(sampleCard, fromTo[0], fromTo[1], 1)
			if body == sampleCard {
				t.Fatal("replacement not applied")
			}
			spec := documentSpecs()[1]
			plan, e := spec.compile(func(_ context.Context, _ string) ([]byte, error) { return []byte(body), nil })
			if e != nil {
				t.Fatal(e)
			}
			got, e := spec.execute(context.Background(), plan, origin+bootstrapCard, "", nil)
			if e == nil || got != nil {
				t.Fatal("invalid card yielded a record", e)
			}
		})
	}
}

func loadSavedReplay(t *testing.T, name string) []byte {
	t.Helper()
	dir := os.Getenv("KIROV_PUBLIC_MARKUP")
	if dir == "" {
		t.Skip("no local HTML capture")
	}
	b, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.HasPrefix(b, []byte{31, 139}) {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		b, err = io.ReadAll(io.LimitReader(z, 4<<20+1))
		if err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestMirCatalogAtomsMatchSavedHTML(t *testing.T) {
	body := loadSavedReplay(t, "mir-list.html")
	want, hasNext, e := parseMirSearch(body, 1)
	if e != nil || len(want) == 0 || !hasNext {
		t.Fatal(e, len(want), hasNext)
	}
	verifyMirCatalog(t, body, want, mirOrigin+mirPage(2))
}

func TestMirCatalogKeepsArticleScope(t *testing.T) {
	doc := `<h1>Дома в Юрьянском районе</h1>
<article><a href="https://dom.mirkvartir.ru/900000101/">Продажа</a></article>
<article><a>Гирсово</a></article>
<article><a href="https://dom.mirkvartir.ru/900000102/">Первая</a><a href="https://dom.mirkvartir.ru/900000103/">Вторая</a><a>ИСКРА</a></article>`
	verifyMirCatalog(t, []byte(doc+`<a href="`+mirPage(3)+`">Другая</a>`), []string{"/900000102/"}, "")
	verifyMirCatalog(t, []byte(doc+`<a href="`+mirPage(2)+`">Следующая</a>`), []string{"/900000102/"}, mirOrigin+mirPage(2))
}

func verifyMirCatalog(t *testing.T, body []byte, want []string, next string) {
	t.Helper()
	spec := documentSpecs()[2]
	plan, e := spec.compile(func(context.Context, string) ([]byte, error) { return body, nil })
	if e != nil {
		t.Fatal(e)
	}
	got, e := spec.execute(context.Background(), plan, mirOrigin+mirPage(1), mirOrigin+mirPage(2), nil)
	if e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(stringsResult(got["paths"].([]any)), want) || got["next_url"] != next {
		t.Fatalf("got %d links; expected %d; next matches: %v", len(got["paths"].([]any)), len(want), got["next_url"] == next)
	}
}

func TestMirCardAtomsMatchSavedHTML(t *testing.T) {
	body := loadSavedReplay(t, "mir-card.html")
	verifyMirCard(t, savedMirCardPath(t, body), body)
}

func TestMirCardAtomsSkipInactiveAndMalformedUnrelatedBlock(t *testing.T) {
	verifyMirCard(t, "/900000101/", []byte(mirFixture))
	verifyMirCard(t, "/900000101/", []byte(strings.ReplaceAll(mirFixture, "InStock", "OutOfStock")))
	verifyMirCard(t, "/900000101/", []byte(`<script type="application/ld+json">{bad}</script>`+mirFixture))
}

func verifyMirCard(t *testing.T, path string, body []byte) {
	t.Helper()
	want, e := parseMirCard(path, body)
	if e != nil {
		t.Fatal(e)
	}
	spec := documentSpecs()[3]
	plan, e := spec.compile(func(context.Context, string) ([]byte, error) { return body, nil })
	if e != nil {
		t.Fatal(e)
	}
	got, e := spec.execute(context.Background(), plan, mirOrigin+path, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	if want == nil {
		if got["record"] != nil {
			t.Fatal("inactive record returned")
		}
		return
	}
	if !reflect.DeepEqual(got["record"], want) {
		t.Fatalf("fields differ: %v", cardDifferentFields(got["record"], want))
	}
}
