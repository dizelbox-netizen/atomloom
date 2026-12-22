package webdata

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// BrowserProgram is a trusted host configuration, never an argument to an
// atom. Read the adapter once so replacing the file cannot change an approved
// process. The interpreter and its installed dependencies are host-managed.
type BrowserProgram struct {
	python string
	script []byte
}

// LoadBrowserProgram validates absolute paths and snapshots a standalone
// Python adapter. No process is started until the first authorized command.
func LoadBrowserProgram(python, script string) (*BrowserProgram, error) {
	invalid := al.Reject(al.Invalid)
	if !filepath.IsAbs(python) || !filepath.IsAbs(script) || !strings.HasSuffix(script, ".py") {
		return nil, invalid
	}
	exe, err := os.Stat(python)
	if err != nil || !exe.Mode().IsRegular() || exe.Mode().Perm()&0111 == 0 {
		return nil, invalid
	}
	st, err := os.Lstat(script)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > al.MaxBytes {
		return nil, invalid
	}
	f, err := os.Open(script)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(st, opened) {
		return nil, invalid
	}
	raw, err := io.ReadAll(io.LimitReader(f, al.MaxBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > al.MaxBytes {
		return nil, invalid
	}
	return &BrowserProgram{python: python, script: raw}, nil
}

// NewSession creates a single-use driver. The caller must defer Close.
// Use one run context and call the driver's methods sequentially.
func (p *BrowserProgram) NewSession() *BrowserProcess {
	return &BrowserProcess{program: p}
}

// BrowserProcess exchanges bounded JSON lines with an isolated adapter.
type BrowserProcess struct {
	program *BrowserProgram
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     *bufio.Reader
	dir     string
	failed  bool
}

func (p *BrowserProcess) start(ctx context.Context) error {
	var err error
	p.dir, err = os.MkdirTemp("", "atomloom-browser-*")
	if err != nil {
		return err
	}
	script := filepath.Join(p.dir, "driver.py")
	if err = os.WriteFile(script, p.program.script, 0600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, p.program.python, "-IB", script)
	cmd.Dir = p.dir
	cmd.Env = []string{"HOME=" + p.dir, "TMPDIR=" + p.dir, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	p.in, err = cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		p.in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	p.cmd, p.out = cmd, bufio.NewReaderSize(out, 1024)
	return nil
}

// Close terminates the session and removes its private working directory.
func (p *BrowserProcess) Close() {
	p.failed = true
	if p.cmd != nil {
		p.in.Close()
		timer := time.AfterFunc(5*time.Second, func() { _ = p.cmd.Process.Kill() })
		_ = p.cmd.Wait()
		timer.Stop()
		p.cmd = nil
	}
	if p.dir != "" {
		_ = os.RemoveAll(p.dir)
		p.dir = ""
	}
}

func (p *BrowserProcess) Do(ctx context.Context, command BrowserCommand) (bool, error) {
	unavailable := al.Reject(al.Unavailable)
	if p.failed || p.program == nil || len(p.program.script) == 0 || ctx.Err() != nil {
		return false, unavailable
	}
	p.failed = true
	if p.cmd == nil && p.start(ctx) != nil {
		return false, unavailable
	}
	if json.NewEncoder(p.in).Encode(command) != nil {
		return false, unavailable
	}
	raw, err := p.out.ReadSlice('\n')
	if err != nil || len(raw) > 128 {
		return false, unavailable
	}
	data, err := al.Decode(raw)
	fields, _ := data.(al.Inputs)
	value, ok := fields["value"].(bool)
	if err != nil || len(fields) != 2 || fields["ok"] != true || !ok {
		return false, unavailable
	}
	p.failed = false
	return value, nil
}
