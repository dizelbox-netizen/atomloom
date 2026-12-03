package buildcandidate

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestBuildCandidateRealGoReproducesWithoutExecutingCandidate(t *testing.T) {
	goPath, modules, cache := os.Getenv("TRADERTIP_BUILD_GO"), os.Getenv("TRADERTIP_BUILD_MODULE_CACHE"), os.Getenv("TRADERTIP_BUILD_CACHE")
	if goPath == "" || modules == "" || cache == "" {
		t.Skip("explicit local toolchain and caches required for the real compiler integration")
	}
	o, compiler := buildFixture(t)
	sentinel := filepath.Join(compiler.root, "candidate-must-never-run")
	main := "package main\nimport \"os\"\nfunc init(){ _ = os.WriteFile(" + strconv.Quote(sentinel) + ", []byte(\"EXECUTED\"),0600) }\nfunc main(){panic(\"a build candidate must not be run\")}\n"
	m, a, id := bundleFixture(t, compiler.root, map[string][]byte{
		"go.mod": []byte("module tradertip\n\ngo 1.21\n"), "go.sum": {}, "main.go": []byte(main),
	})
	o.Manifest, o.Archive, o.ExpectedCodeSHA256 = m, a, id
	o.Go, o.ModuleCache, o.BuildCache, o.Timeout = goPath, modules, cache, 120*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	r, err := Run(ctx, o)
	if err != nil || !r.Reproducible || len(r.Builds) != 2 || r.Builds[0].BinarySHA256 != r.Builds[1].BinarySHA256 || r.BinarySHA256 == "" {
		t.Fatal("real Go build did not reproduce", err)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("candidate init was executed")
	}
	raw, err := ReadRegular(filepath.Join(o.Output, "report.json"), ReportMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	inspected, err := Inspect(o.Output, hash(raw))
	if err != nil || inspected.BinarySHA256 != r.BinarySHA256 || inspected.ExecutionAuthorized || inspected.ToolchainAttested {
		t.Fatal("real compiler artifact not inspectable", err)
	}
	t.Log("real compiler integration", r.BinarySHA256, "two builds; candidate not executed")
}
