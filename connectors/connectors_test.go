package connectors

import (
	"os"
	"testing"
)

func TestFiles(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	f := Files{Root: root}
	if f.Write("x", []byte("a")) != nil || f.Write("x", nil) == nil {
		t.Fatal("create")
	}
	root.Symlink("x", "link")
	for _, bad := range []string{"link", "../file", "/absolute", "nested/leaf"} {
		if _, e := f.Read(bad); e == nil || f.Write(bad, nil) == nil {
			t.Fatal(bad)
		}
	}
	f.Overwrite = true
	if f.Write("x", []byte("b")) != nil {
		t.Fatal()
	}
	if b, e := f.Read("x"); e != nil || b != "b" {
		t.Fatal(e)
	}
}
