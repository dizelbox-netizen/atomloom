//go:build darwin || linux || freebsd

package atomloom

import (
	"encoding/json"
	"io"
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

const maxFileStoreSize = 64 << 20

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

// OpenExistingFileStore takes the exclusive writer lock for a previously
// initialized owner-private store. No directory, lock or state is created
// even if required files are missing. The directory remains trusted and
// owner-managed, as with OpenFileStore.
func OpenExistingFileStore(dir string) (*FileStore, error) {
	before, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil, Reject(Unavailable)
	}
	if err != nil || !before.IsDir() || !fileStoreOwnerPrivate(before) {
		return nil, Reject(Denied)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "store.lock"), os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, Reject(Unavailable)
	}
	info, err := lock.Stat()
	after, statErr := os.Lstat(dir)
	if err != nil || !info.Mode().IsRegular() || !fileStoreOwnerPrivate(info) ||
		statErr != nil || !os.SameFile(before, after) || !after.IsDir() || !fileStoreOwnerPrivate(after) {
		lock.Close()
		return nil, Reject(Denied)
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, Reject(Conflict)
	}
	db := &FileStore{path: filepath.Join(dir, "state.json"), lock: lock}
	if _, err = ReadExistingFileStore(dir); err != nil {
		db.Close()
		return nil, err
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

// ReadExistingFileStore takes one read-only snapshot of an owner-private
// store. It does not initialize state, create a lock, or block a writer.
// A successful read identifies one atomically published file, not a live lease
// or an acknowledgement that the publisher synced the directory.
func ReadExistingFileStore(dir string) (State, error) {
	first, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return State{}, Reject(Unavailable)
	}
	if err != nil || !first.IsDir() || !fileStoreOwnerPrivate(first) {
		return State{}, Reject(Denied)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return State{}, Reject(Unavailable)
	}
	defer root.Close()
	anchored, err := root.Stat(".")
	if err != nil || !os.SameFile(first, anchored) || !fileStoreOwnerPrivate(anchored) {
		return State{}, Reject(Denied)
	}
	for attempt := 0; attempt < 4; attempt++ {
		state, again, e := readExistingState(root)
		if !again {
			return state, e
		}
	}
	return State{}, Reject(Temporary)
}

func fileStoreOwnerPrivate(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0077 == 0
}

func readExistingState(root *os.Root) (State, bool, error) {
	first, err := root.Lstat("state.json")
	if os.IsNotExist(err) {
		return State{}, false, Reject(Unavailable)
	}
	if err != nil || !first.Mode().IsRegular() || !fileStoreOwnerPrivate(first) || first.Size() > maxFileStoreSize {
		return State{}, false, Reject(Conflict)
	}
	file, err := root.OpenFile("state.json", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return State{}, false, Reject(Unavailable)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !fileStoreOwnerPrivate(opened) || opened.Size() > maxFileStoreSize {
		return State{}, false, Reject(Conflict)
	}
	// A writer may have replaced the file between Lstat and open. Retry;
	// never read a different file or follow a checked path replacement.
	if !os.SameFile(first, opened) {
		return State{}, true, nil
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxFileStoreSize+1))
	if err != nil || len(raw) > maxFileStoreSize {
		return State{}, false, Reject(Conflict)
	}
	state, err := decodeFileStoreState(raw)
	return state, false, err
}

func decodeFileStoreState(b []byte) (State, error) {
	var s State
	var x envelope
	if json.Unmarshal(b, &x) != nil || digest(x.Body) != x.Checksum || json.Unmarshal(x.Body, &s) != nil || s.Format != 1 || s.Intents == nil || s.Grants == nil || s.Spent == nil || s.Data == nil {
		return State{}, Reject(Conflict)
	}
	return s, nil
}

func (f *FileStore) load() (State, error) {
	if f.lock == nil {
		return State{}, Reject(Unavailable)
	}
	info, e := os.Lstat(f.path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxFileStoreSize {
		return State{}, Reject(Conflict)
	}
	b, e := os.ReadFile(f.path)
	if e != nil {
		return State{}, Reject(Conflict)
	}
	return decodeFileStoreState(b)
}

func (f *FileStore) save(s State) error {
	dir := filepath.Dir(f.path)
	b, e := json.Marshal(s)
	if e != nil {
		return Reject(Invalid)
	}
	bytes, e := json.Marshal(envelope{b, digest(json.RawMessage(b))})
	if e != nil || len(bytes) > maxFileStoreSize {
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
