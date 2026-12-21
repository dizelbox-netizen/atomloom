// Package connectors defines host-owned integrations. No client is enabled implicitly.
package connectors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

type Browser interface {
	Open(context.Context, string) (Session, error)
}

type Session interface {
	Page(context.Context, string) (string, error)
	Close() error
}

func Browse(ctx context.Context, b Browser, run, target string) (string, error) {
	s, e := b.Open(ctx, run)
	if e != nil {
		return "", al.Reject(al.Unavailable)
	}
	var closeOnce sync.Once
	closeSession := func() { closeOnce.Do(func() { _ = s.Close() }) }
	stop := context.AfterFunc(ctx, closeSession)
	defer stop()
	defer closeSession()
	return s.Page(ctx, target)
}

type Mail interface {
	Draft(context.Context, al.Inputs) (al.Inputs, error)
	al.Provider
}

type Notifications interface{ al.Provider }
type Applications interface {
	Get(context.Context, string) (al.Inputs, error)
	al.Provider
}

type Tickets interface {
	Quote(context.Context, al.Inputs) (al.Inputs, error)
	al.Provider
}

type Payment interface{ al.Provider }
type Logs interface {
	Read(context.Context, string, int) ([]al.Inputs, string, error)
}

type Model interface {
	Propose(context.Context, string, []al.Spec) ([]byte, error)
}

// Files accepts single-component names only. The root is selected by the host.
type Files struct {
	Root      *os.Root
	Overwrite bool
}

func nameOK(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\:\x00") && !strings.HasPrefix(name, ".") && len(name) < 200
}

func (f Files) Read(name string) (string, error) {
	if !nameOK(name) {
		return "", al.Reject(al.Denied)
	}
	fi, e := f.Root.Lstat(name)
	if e != nil || !fi.Mode().IsRegular() {
		return "", al.Reject(al.Denied)
	}
	file, e := f.Root.Open(name)
	if e != nil {
		return "", al.Reject(al.Unavailable)
	}
	defer file.Close()
	check, e := file.Stat()
	if e != nil || !os.SameFile(fi, check) {
		return "", al.Reject(al.Denied)
	}
	b, e := io.ReadAll(io.LimitReader(file, al.MaxBytes+1))
	if e != nil || len(b) > al.MaxBytes || !utf8.Valid(b) {
		return "", al.Reject(al.Invalid)
	}
	return string(b), nil
}

func (f Files) Write(name string, b []byte) error {
	if !nameOK(name) || len(b) > al.MaxBytes {
		return al.Reject(al.Denied)
	}
	if st, e := f.Root.Lstat(name); e == nil && (!st.Mode().IsRegular() || !f.Overwrite) {
		return al.Reject(al.Denied)
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	tmp := ".new-" + hex.EncodeToString(nonce[:])
	file, e := f.Root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer f.Root.Remove(tmp)
	_, e = file.Write(b)
	if e == nil {
		e = file.Sync()
	}
	if file.Close() != nil || e != nil {
		return al.Reject(al.Unavailable)
	}
	if f.Overwrite {
		e = f.Root.Rename(tmp, name)
	} else {
		e = f.Root.Link(tmp, name)
	}
	if e != nil {
		return al.Reject(al.Conflict)
	}
	return nil
}
