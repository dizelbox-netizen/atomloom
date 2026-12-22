package webdata

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBrowserProgramIsolation(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil || !filepath.IsAbs(python) {
		t.Skip("requires Python 3")
	}
	t.Setenv("DRIVER_PRIVATE_TEST", "redacted")
	root := t.TempDir()
	file := filepath.Join(root, "test.py")
	code := `import os, json, sys
assert sys.flags.isolated and sys.dont_write_bytecode
assert os.path.samefile(os.getcwd(),os.environ["HOME"])
assert "DRIVER_PRIVATE_TEST" not in os.environ
for line in sys.stdin:
    print(json.dumps({"ok": True, "value": json.loads(line)["op"] == "open"}), flush=True)
`
	if err := os.WriteFile(file, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"python3", file}, {python, "relative.py"}, {python, root}, {root, file}} {
		if _, err := LoadBrowserProgram(p[0], p[1]); err == nil {
			t.Fatal("untrusted paths accepted")
		}
	}
	adapter, err := LoadBrowserProgram(python, file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("raise RuntimeError()"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 2 {
		d := adapter.NewSession()
		defer d.Close()
		for _, op := range []string{"open", "button"} {
			if value, err := d.Do(ctx, BrowserCommand{Op: op}); err != nil || value != (op == "open") {
				t.Fatalf("adapter %v %v", value, err)
			}
		}
		path := d.dir
		d.Close()
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("driver directory not removed")
		}
		if _, err := d.Do(ctx, BrowserCommand{Op: "open"}); err == nil {
			t.Fatal("reused closed driver")
		}
	}
}
