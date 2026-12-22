package process

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func streamFilePlan(t *testing.T) *al.Plan {
	t.Helper()
	f := al.New("source", al.Ports{"n": al.Int})
	f.Outputs["exact"] = al.Ref("inputs.n")
	p, e := al.Compile(al.Snapshot{}, f)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestJSONLNewFileCommit(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	p := streamFilePlan(t)
	never := streamReader(func([]byte) (int, error) { t.Fatal("preflight read source"); return 0, io.EOF })
	run := func(pin, name string, in io.Reader, max int64) error {
		return RunPureJSONLToFile(ctx, p, pin, in, root, name, 3, max)
	}
	verify := func(want int) {
		t.Helper()
		list, e := os.ReadDir(dir)
		if e != nil || len(list) != want {
			t.Fatal(list, e)
		}
	}
	if e := run("bad", "out.jsonl", never, 5000); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if e := run(p.Hash(), "../escape", never, 5000); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if e := run(p.Hash(), "out.jsonl", strings.NewReader("{\"n\":1}\nwrong"), 5000); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if e := run(p.Hash(), "out.jsonl", strings.NewReader("{\"n\":1}\n"), 10); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	verify(0)
	cancelCtx, cancel := context.WithCancel(ctx)
	blocked := streamReader(func(b []byte) (int, error) { cancel(); return copy(b, "\"bad\""), io.EOF })
	if e := RunPureJSONLToFile(cancelCtx, p, p.Hash(), blocked, root, "out.jsonl", 3, 5000); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	verify(0)
	if e := run(p.Hash(), "out.jsonl", strings.NewReader("{\"n\":9223372036854775807}\n"), 5000); e != nil {
		t.Fatal(e)
	}
	verify(1)
	old, e := os.ReadFile(filepath.Join(dir, "out.jsonl"))
	if e != nil || string(old) != "{\"index\":0,\"outputs\":{\"exact\":9223372036854775807},\"type\":\"record\"}\n{\"records\":1,\"type\":\"complete\"}\n" {
		t.Fatal(string(old), e)
	}
	if e := run(p.Hash(), "out.jsonl", never, 5000); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	appeared := false
	race := streamReader(func(b []byte) (int, error) {
		if appeared {
			return 0, io.EOF
		}
		appeared = true
		if e := os.WriteFile(filepath.Join(dir, "race.jsonl"), []byte("unrelated"), 0600); e != nil {
			t.Fatal(e)
		}
		return copy(b, "{\"n\":1}\n"), io.EOF
	})
	if e := run(p.Hash(), "race.jsonl", race, 5000); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	verify(2)
	b, e := os.ReadFile(filepath.Join(dir, "race.jsonl"))
	if e != nil || string(b) != "unrelated" {
		t.Fatal(string(b), e)
	}
	if e = os.Symlink("out.jsonl", filepath.Join(dir, "link.jsonl")); e == nil {
		if e := run(p.Hash(), "link.jsonl", never, 5000); !al.Is(e, al.Conflict) {
			t.Fatal(e)
		}
		verify(3)
	}
}

func TestJSONLFileUsesOpenedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("renaming an opened directory is host dependent")
	}
	parent := t.TempDir()
	first, moved := filepath.Join(parent, "root"), filepath.Join(parent, "moved")
	if e := os.Mkdir(first, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := os.OpenRoot(first)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	p := streamFilePlan(t)
	src := streamReader(func(b []byte) (int, error) {
		if e := os.Rename(first, moved); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(first, 0700); e != nil {
			t.Fatal(e)
		}
		return copy(b, "{\"n\":1}\n"), io.EOF
	})
	if e := RunPureJSONLToFile(context.Background(), p, p.Hash(), src, root, "out.jsonl", 2, 5000); e != nil {
		t.Fatal(e)
	}
	if entries, e := os.ReadDir(first); e != nil || len(entries) != 0 {
		t.Fatal(entries, e)
	}
	if entries, e := os.ReadDir(moved); e != nil || len(entries) != 1 || entries[0].Name() != "out.jsonl" {
		t.Fatal(entries, e)
	}
}
