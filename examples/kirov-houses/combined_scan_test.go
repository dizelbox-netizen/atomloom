package kirovhouses

import (
	"context"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTwoScopedBranchesActuallyOverlap(t *testing.T) {
	var starts atomic.Int32
	both := make(chan struct{})
	mark := func(ctx context.Context) error {
		if starts.Add(1) == 2 {
			close(both)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-both:
			return nil
		}
	}
	m2 := func(ctx context.Context, path string) ([]byte, error) {
		if path == district {
			if e := mark(ctx); e != nil {
				return nil, e
			}
			return []byte(sampleIndex), nil
		}
		if path == bootstrapCard {
			return []byte(sampleCard), nil
		}
		t.Errorf("unexpected M2 path %q", path)
		return nil, al.Reject(al.Denied)
	}
	mir := func(ctx context.Context, path string) ([]byte, error) {
		if path == mirPage(1) {
			if e := mark(ctx); e != nil {
				return nil, e
			}
			return []byte(`<h1>Дома в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article>`), nil
		}
		if path == "/900000101/" {
			return []byte(mirFixture), nil
		}
		t.Errorf("unexpected Mir path %q", path)
		return nil, al.Reject(al.Denied)
	}
	out, e := runScopedParallel(context.Background(), documentSpecs(), m2, mir, func(context.Context) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"main", "mirkvartir"} {
		branch := out["branches"].(al.Inputs)[key].(al.Inputs)["result"].(al.Inputs)
		if branch["ok"] != true || len(branch["value"].(al.Inputs)["rows"].([]any)) != 1 {
			t.Fatal(branch)
		}
	}
}

func TestScopedParallelIncludesOneUnavailableBranch(t *testing.T) {
	m2 := func(_ context.Context, path string) ([]byte, error) {
		if path == district {
			return []byte(sampleIndex), nil
		}
		if path == bootstrapCard {
			return []byte(sampleCard), nil
		}
		return nil, al.Reject(al.Denied)
	}
	mir := func(context.Context, string) ([]byte, error) { return nil, al.Reject(al.Unavailable) }
	out, e := runScopedParallel(context.Background(), documentSpecs(), m2, mir, func(context.Context) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	branches := out["branches"].(al.Inputs)
	if branches["main"].(al.Inputs)["result"].(al.Inputs)["ok"] != true || branches["mirkvartir"].(al.Inputs)["result"].(al.Inputs)["code"] != string(al.Unavailable) {
		t.Fatal(branches)
	}
}
