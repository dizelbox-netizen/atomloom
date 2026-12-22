package kirovhouses

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAuthoredPaginationStopsAndPreservesScope(t *testing.T) {
	for _, spec := range []sourceDoc{documentSpecs()[0], documentSpecs()[2]} {
		t.Run(spec.site, func(t *testing.T) {
			var calls []string
			put := func(ctx context.Context, p string) ([]byte, error) {
				t.Helper()
				calls = append(calls, p)
				next := ""
				if len(calls) == 1 {
					next = spec.anchor + spec.catalogPage(2)
				}
				if spec.site == "m2bomber" {
					return []byte(sampleIndex + `<link rel="next" href="` + next + `">`), nil
				}
				return []byte(`<h1>Дома в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article><a href="` + next + `">Ещё</a>`), nil
			}
			var m documentCounters
			paths, limited, e := spec.walkCatalog(context.Background(), put, &m)
			if e != nil || limited || len(paths) != 1 || len(calls) != 2 || calls[0] != spec.catalogPage(1) || calls[1] != spec.catalogPage(2) || m.CatalogParsed != 2 || m.CatalogFetched != 2 {
				t.Fatal(paths, limited, calls, m, e)
			}
		})
	}
}

func TestEditablePaginationBudgetAndGuard(t *testing.T) {
	raw := WorkflowFormula()
	changed := strings.Replace(raw, "iterate pages limit 4 then kirov.m2bomber_page", "iterate pages limit 1 then kirov.m2bomber_page", 1)
	_, specs, e := workflowParts(changed)
	if e != nil {
		t.Fatal(e)
	}
	spec := specs[0]
	calls := 0
	put := func(_ context.Context, p string) ([]byte, error) {
		calls++
		return []byte(sampleIndex + `<link rel="next" href="` + origin + spec.catalogPage(2) + `">`), nil
	}
	var m documentCounters
	if _, limited, e := spec.walkCatalog(context.Background(), put, &m); e != nil || !limited || calls != 1 {
		t.Fatal(limited, calls, e)
	}
	wrong := strings.Replace(raw, `"url":"`+origin+spec.catalogPage(1)+`"`, `"url":"https://example.test/forbidden"`, 1)
	_, specs, e = workflowParts(wrong)
	if e != nil {
		t.Fatal(e)
	}
	calls = 0
	if _, _, e = specs[0].walkCatalog(context.Background(), put, &m); !al.Is(e, al.Denied) || calls != 0 {
		t.Fatal(calls, e)
	}
}
