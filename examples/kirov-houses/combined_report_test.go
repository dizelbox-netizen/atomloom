package kirovhouses

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWorkingBundleParallelReportMatchesLegacyAndPersistsLocally(t *testing.T) {
	ctx := context.Background()
	source := WorkflowFormula()
	entry, specs, e := workflowParts(source)
	if e != nil {
		t.Fatal(e)
	}
	program, e := combinedSource(source)
	if e != nil || len(program) != 5 {
		t.Fatal(e, len(program))
	}
	m2 := func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case district:
			return []byte(sampleIndex), nil
		case bootstrapCard:
			return []byte(sampleCard), nil
		}
		return nil, al.Reject(al.Denied)
	}
	mir := func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case mirPage(1):
			return []byte(`<h1>Дома в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article>`), nil
		case "/900000101/":
			return []byte(mirFixture), nil
		}
		return nil, al.Reject(al.Denied)
	}
	noPause := func(context.Context) error { return nil }
	for _, test := range []struct {
		name string
		a, b getPublic
	}{
		{"both", m2, mir},
		{"one unavailable", m2, func(context.Context, string) ([]byte, error) { return nil, al.Reject(al.Unavailable) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			expected, e := scanParallel(ctx, nil,
				func(ctx context.Context) (al.Inputs, error) {
					return collectM2WithPlans(ctx, test.a, noPause, specs[0], specs[1])
				},
				func(ctx context.Context) (al.Inputs, error) {
					return collectMirWithPlans(ctx, test.b, noPause, specs[2], specs[3])
				})
			if e != nil {
				t.Fatal(e)
			}
			provider := func(c context.Context) (al.Inputs, error) {
				return reportScopedParallel(c, specs, test.a, test.b, noPause, program, nil)
			}
			got, e := provider(ctx)
			if e != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("report mismatch: %v\n%#v\n%#v", e, got, expected)
			}
			path := filepath.Join(t.TempDir(), "registry.json")
			prepared, e := preparationSource(source)
			if e != nil {
				t.Fatal(e)
			}
			publish, e := publicationSource(source)
			if e != nil {
				t.Fatal(e)
			}
			if _, e := refreshSource(ctx, path, entry, nil, provider, prepared, publish); e != nil {
				t.Fatal(e)
			}
			saved, e := Saved(path)
			if e != nil || len(saved["listings"].([]any)) != len(expected["rows"].([]any)) {
				t.Fatal(saved, e)
			}
		})
	}
	off := func(context.Context, string) ([]byte, error) { return nil, al.Reject(al.Unavailable) }
	if _, e = reportScopedParallel(ctx, specs, off, off, noPause, program, nil); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
}
