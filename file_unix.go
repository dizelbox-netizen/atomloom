//go:build darwin || linux || freebsd

package atomloom

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

type FileStore struct {
	mu   sync.Mutex
	path string
	lock *os.File
}

type envelope struct {
	Body     json.RawMessage
	Checksum string
}

// OpenFileStore takes an exclusive process lock in a trusted private directory.
func OpenFileStore(dir string) (*FileStore, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, Reject(Unavailable)
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, Reject(Denied)
	}
	lock, e := os.OpenFile(filepath.Join(dir, "store.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, Reject(Unavailable)
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, Reject(Conflict)
	}
	db := &FileStore{path: filepath.Join(dir, "state.json"), lock: lock}
	if _, err := os.Lstat(db.path); os.IsNotExist(err) {
		e = db.save(newState())
	} else {
		_, e = db.load()
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return db, nil
}

func (f *FileStore) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lock == nil {
		return nil
	}
	e := f.lock.Close()
	f.lock = nil
	return e
}

func (f *FileStore) load() (State, error) {
	var s State
	if f.lock == nil {
		return s, Reject(Unavailable)
	}
	info, e := os.Lstat(f.path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 64<<20 {
		return s, Reject(Conflict)
	}
	b, e := os.ReadFile(f.path)
	var x envelope
	if e != nil || json.Unmarshal(b, &x) != nil || digest(x.Body) != x.Checksum || json.Unmarshal(x.Body, &s) != nil || s.Format != 1 || s.Intents == nil || s.Grants == nil || s.Spent == nil || s.Data == nil {
		return s, Reject(Conflict)
	}
	return s, nil
}

func (f *FileStore) save(s State) error {
	dir := filepath.Dir(f.path)
	b, e := json.Marshal(s)
	if e != nil {
		return Reject(Invalid)
	}
	bytes, e := json.Marshal(envelope{b, digest(json.RawMessage(b))})
	if e != nil || len(bytes) > 64<<20 {
		return Reject(Limit)
	}
	tmp, e := os.CreateTemp(dir, ".txn-")
	if e != nil {
		return Reject(Unavailable)
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(bytes)
	if e == nil {
		e = tmp.Sync()
	}
	closeErr := tmp.Close()
	if e != nil || closeErr != nil || os.Rename(tmp.Name(), f.path) != nil {
		return Reject(Unavailable)
	}
	d, e := os.Open(dir)
	if e != nil {
		return Reject(Unavailable)
	}
	defer d.Close()
	if d.Sync() != nil {
		return Reject(Unavailable)
	}
	return nil
}

func (f *FileStore) View(fn func(State) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, e := f.load()
	if e != nil {
		return e
	}
	return fn(s)
}

func (f *FileStore) Update(fn func(*State) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, e := f.load()
	if e != nil {
		return e
	}
	if e = fn(&s); e != nil {
		return e
	}
	s.Revision++
	return f.save(s)
}
