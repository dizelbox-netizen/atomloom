//go:build darwin || linux || freebsd

package process

import (
	"os"
	"path/filepath"
	"sync"

	al "github.com/dizelbox-netizen/atomloom"
)

// OpenCoordinatorStore shares an existing owner-private local store between
// processes. Each transaction takes the FileStore lock, then releases it before
// the caller does work. A competing lock returns Conflict without invoking the
// callback. The directory and its lock must remain under one trusted owner.
func OpenCoordinatorStore(dir string) (al.Store, error) {
	if dir == "" {
		return nil, al.Reject(al.Invalid)
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	s := &coordinatorStore{path: path}
	if err := s.transaction(func(*al.FileStore) error { return nil }); err != nil {
		return nil, err
	}
	return s, nil
}

type coordinatorStore struct {
	mu        sync.Mutex
	path      string
	dir, lock os.FileInfo
}

func (s *coordinatorStore) transaction(fn func(*al.FileStore) error) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := al.OpenExistingFileStore(s.path)
	if err != nil {
		return err
	}
	defer func() {
		if e := db.Close(); e != nil && err == nil {
			err = al.Reject(al.Unavailable)
		}
	}()
	// State files are atomically replaced. The directory and lock are stable:
	// an old handle must not continue in a newly provisioned store at this path.
	dir, dErr := os.Lstat(s.path)
	lock, lErr := os.Lstat(filepath.Join(s.path, "store.lock"))
	if dErr != nil || lErr != nil || !dir.IsDir() || !lock.Mode().IsRegular() {
		return al.Reject(al.Conflict)
	}
	if s.dir == nil {
		s.dir, s.lock = dir, lock
	} else if !os.SameFile(s.dir, dir) || !os.SameFile(s.lock, lock) {
		return al.Reject(al.Conflict)
	}
	return fn(db)
}

func (s *coordinatorStore) View(fn func(al.State) error) error {
	return s.transaction(func(db *al.FileStore) error { return db.View(fn) })
}

func (s *coordinatorStore) Update(fn func(*al.State) error) error {
	return s.transaction(func(db *al.FileStore) error { return db.Update(fn) })
}
