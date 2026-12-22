package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func TestLocalHandoffRejectsBadOperands(t *testing.T) {
	var reg al.Registry
	dir := t.TempDir()
	args := []string{"verify-local-handoff", "goal", "candidate", "oracle", "job", "--review", dir, "--sha256", strings.Repeat("a", 64)}
	check := func(a []string, code al.Code) {
		t.Helper()
		out, err := localHandoffCommand(context.Background(), reg.Snapshot(), a)
		if out != nil || !al.Is(err, code) {
			t.Fatalf("got %v and %v, want %s", out, err, code)
		}
	}
	check(args[:7], al.Invalid)
	check(args, al.Unavailable)
	check(append(append([]string{}, args[:8]...), "untrusted"), al.Invalid)
	regular := filepath.Join(dir, "large-review.json")
	if err := os.WriteFile(regular, []byte(strings.Repeat(" ", lab.MaxHandoffReviewBytes+1)), 0600); err != nil {
		t.Fatal(err)
	}
	args[6] = regular
	check(args, al.Limit)
	link := filepath.Join(dir, "symlink.json")
	if err := os.Symlink(regular, link); err != nil {
		t.Skipf("cannot create synthetic symlink: %v", err)
	}
	args[6] = link
	check(args, al.Unavailable)
}
