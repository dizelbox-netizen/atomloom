//go:build darwin || linux || freebsd

package main

import (
	"io"
	"os"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

// An owner-secret token is a single-link regular file owned by the effective
// user, with exactly 0400 or 0600 permissions. Re-open without following a
// terminal symlink and check identity/permissions again. The private owner
// directory and OS permissions remain trusted; mode/owner/link checks are
// not a general ACL audit or a defense against the owner or root.
func reducerTokenPrivate(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 || info.Mode().Perm() != 0400 && info.Mode().Perm() != 0600 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
}

func readReducerTokenFile(path string) ([]byte, error) {
	before, e := os.Lstat(path)
	if e != nil || !reducerTokenPrivate(before) {
		return nil, al.Reject(al.Denied)
	}
	if before.Size() != apphost.DurableReducerTokenBytes && before.Size() != apphost.DurableReducerTokenBytes+1 {
		return nil, al.Reject(al.Invalid)
	}
	file, e := openHubFile(path)
	if e != nil {
		return nil, al.Reject(al.Denied)
	}
	defer file.Close()
	opened, e := file.Stat()
	if e != nil || !reducerTokenPrivate(opened) || !os.SameFile(before, opened) || opened.Size() != before.Size() || !opened.ModTime().Equal(before.ModTime()) {
		return nil, al.Reject(al.Conflict)
	}
	raw, e := io.ReadAll(io.LimitReader(file, apphost.DurableReducerTokenBytes+2))
	if e != nil {
		clear(raw)
		return nil, al.Reject(al.Unavailable)
	}
	after, e := file.Stat()
	named, nameErr := os.Lstat(path)
	if e != nil || nameErr != nil || !reducerTokenPrivate(after) || !reducerTokenPrivate(named) || !os.SameFile(opened, after) ||
		!os.SameFile(opened, named) || after.Size() != opened.Size() || named.Size() != opened.Size() ||
		int64(len(raw)) != opened.Size() || !after.ModTime().Equal(opened.ModTime()) || !named.ModTime().Equal(opened.ModTime()) {
		clear(raw)
		return nil, al.Reject(al.Conflict)
	}
	// Permit only the conventional single final LF in a token file.
	if len(raw) == apphost.DurableReducerTokenBytes+1 && raw[len(raw)-1] == '\n' {
		raw[len(raw)-1] = 0
		raw = raw[:len(raw)-1]
	}
	if e := apphost.CheckDurableReducerToken(raw); e != nil {
		clear(raw)
		return nil, e
	}
	return raw, nil
}
