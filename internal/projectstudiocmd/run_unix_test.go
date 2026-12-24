//go:build darwin || linux || freebsd

package projectstudiocmd

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageStudioV2CLIBeforeInitialization(t *testing.T) {
	for _, registryOuter := range []bool{true, false} {
		for _, caseAlias := range []bool{false, true} {
			label := "project-outer"
			if registryOuter {
				label = "registry-outer"
			}
			if caseAlias {
				label += "-case-alias"
			}
			t.Run(label, func(t *testing.T) {
				base, e := filepath.EvalSymlinks(t.TempDir())
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Chmod(base, 0700); e != nil {
					t.Fatal(e)
				}
				outer := filepath.Join(base, "outer")
				if e = os.Mkdir(outer, 0700); e != nil {
					t.Fatal(e)
				}
				inner := filepath.Join(outer, "inner")
				if e = os.Mkdir(inner, 0700); e != nil {
					t.Fatal(e)
				}
				if caseAlias {
					alias := filepath.Join(base, "OUTER")
					a, e := os.Lstat(alias)
					if os.IsNotExist(e) {
						t.Skip("case-sensitive volume")
					}
					if e != nil {
						t.Fatal(e)
					}
					b, e := os.Lstat(outer)
					if e != nil || !os.SameFile(a, b) {
						t.Fatal(e)
					}
					inner = filepath.Join(alias, "inner")
				}
				project, registry := outer, inner
				if registryOuter {
					project, registry = inner, outer
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				e = Run(ctx, []string{"--addr", "127.0.0.1:0", "--project-root", project, "--registry-root", registry, "--owner", "synthetic", "--label", "Lab", "--init-registry", "--create-project-data", "--register-project", "--grant", "project_data.list@1.0.0:"}, io.Discard)
				if !al.Is(e, al.Denied) {
					t.Fatal("nested CLI admitted", e)
				}
				for _, p := range []string{filepath.Join(project, "data"), filepath.Join(registry, "storage-registry")} {
					if _, e = os.Lstat(p); !os.IsNotExist(e) {
						t.Fatal("CLI refusal initialized storage", e)
					}
				}
			})
		}
	}
}
