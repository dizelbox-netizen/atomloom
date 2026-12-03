package buildcandidate

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRunLedgerMissingAssetsStopsBeforeCompiler(t *testing.T) {
	o, compiler := buildFixture(t)
	o.Manifest, o.Archive, o.ExpectedCodeSHA256 = bundleFixture(t, filepath.Dir(o.Manifest), map[string][]byte{
		"go.mod": []byte("module tradertip\n\ngo 1.21\n"), "go.sum": {}, "main.go": []byte("package main\nfunc main() {}\n"),
		"webui/assets/research_runs.js": []byte("/* synthetic ledger */"),
	})
	r, err := run(context.Background(), o, compiler.execute)
	if err == nil || r.Status != "FAILED" || len(compiler.calls) != 0 {
		t.Fatalf("incomplete run ledger reached compiler: status=%s calls=%d err=%v", r.Status, len(compiler.calls), err)
	}
}

func TestRunLedgerCompleteAssetsRemainDeclaredAndReproducible(t *testing.T) {
	o, compiler := buildFixture(t)
	o.Manifest, o.Archive, o.ExpectedCodeSHA256 = bundleFixture(t, filepath.Dir(o.Manifest), map[string][]byte{
		"go.mod": []byte("module tradertip\n\ngo 1.21\n"), "go.sum": {}, "main.go": []byte("package main\nfunc main() {}\n"),
		"webui/assets/research_runs.js": []byte("/* synthetic ledger */"), "webui/assets/portfolio_runs.json": []byte("{}"),
		"webui/assets/portfolio_runs.csv": []byte("id,status\n"),
	})
	r, err := run(context.Background(), o, compiler.execute)
	if err != nil || !r.Reproducible || r.SourceFiles != 6 || r.CodeSHA256 != o.ExpectedCodeSHA256 {
		t.Fatal("complete static resources failed declared reproducible build", err)
	}
}
