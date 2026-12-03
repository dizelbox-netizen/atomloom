package proactive

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// This is an analytics journal, not an idempotent execution ledger. A failure
// must never propagate to broker retries or reverse already settled cash.
type RegistryWriterStatus struct {
	Scope            string `json:"scope"`
	Status           string `json:"status"`
	Reason           string `json:"reason,omitempty"`
	CompletedAppends uint64 `json:"completedAppends"`
}
type registryWriter struct {
	mu        sync.Mutex
	failure   string // sticky; neither BeginDay nor replay clears this process diagnostic
	completed uint64
}

func (w *registryWriter) status(path string) RegistryWriterStatus {
	s := RegistryWriterStatus{Scope: "current_controller", Status: "NOT_OBSERVED", CompletedAppends: w.completed}
	if path == "" {
		s.Status = "DISABLED"
	} else if w.failure != "" {
		s.Status = "REVIEW_REQUIRED"
		s.Reason = w.failure
	} else if w.completed > 0 {
		s.Status = "SYNCED"
	}
	return s
}

type registryFile interface {
	io.Reader
	io.Writer
	Stat() (os.FileInfo, error)
	Sync() error
	Close() error
}

// Per-call operations let tests inject short writes, sync and close failures
// without a mutable global or any injection capability in Controller/config.
type registryIO struct {
	open    func(string, int, os.FileMode) (registryFile, error)
	mkdir   func(string, os.FileMode) error
	remove  func(string) error
	syncDir func(string) error
}

func defaultRegistryIO() registryIO {
	return registryIO{open: func(p string, f int, m os.FileMode) (registryFile, error) { return os.OpenFile(p, f, m) }, mkdir: os.Mkdir, remove: os.Remove, syncDir: syncRegistryDir}
}
func prepareRegistryDirectory(path string, ops registryIO) bool {
	var missing []string
	for p := path; ; p = filepath.Dir(p) {
		_, info, err := inspectRegistryPath(p, true)
		if err != nil {
			return false
		}
		if info != nil {
			if !info.IsDir() {
				return false
			}
			break
		}
		missing = append(missing, p)
		if filepath.Dir(p) == p {
			return false
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		p := missing[i]
		if ops.mkdir(p, 0700) != nil || ops.syncDir(filepath.Dir(p)) != nil {
			return false
		}
	}
	return true
}
func syncRegistryDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	err = f.Sync()
	closed := f.Close()
	if err != nil {
		return err
	}
	return closed
}

func (c *Controller) appendRegistry(row regLine) {
	if c.regPath == "" {
		return
	} // isolated replay has no filesystem capability
	c.registry.mu.Lock()
	defer c.registry.mu.Unlock()
	if c.registry.failure != "" {
		return
	} // never retry an uncertain append
	if reason := appendRegistryOutcome(c.regPath, row, defaultRegistryIO()); reason != "" {
		c.registry.failure = reason
		log.Printf("proactive registry: persistence requires review (%s); settled execution is unchanged", reason)
		return
	}
	c.registry.completed++
}

func appendRegistryOutcome(path string, row regLine, ops registryIO) string {
	abs, _, err := inspectRegistryPath(path, true)
	if err != nil {
		return "UNSAFE_REGISTRY_PATH"
	}
	parent := filepath.Dir(abs)
	if !prepareRegistryDirectory(parent, ops) {
		return "REGISTRY_DIRECTORY_FAILED"
	}
	if _, _, err = inspectRegistryPath(abs, true); err != nil {
		return "UNSAFE_REGISTRY_PATH"
	}
	marker := abs + ".pending"
	if _, info, e := inspectRegistryPath(marker, true); e != nil || info != nil {
		return "APPEND_PENDING_OR_UNSAFE"
	}
	f, err := ops.open(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "PENDING_CREATE_FAILED"
	}
	const intent = "proactive-registry-append-pending-v1\n"
	n, writeErr := f.Write([]byte(intent))
	var reason string
	if writeErr != nil || n != len(intent) {
		reason = "PENDING_WRITE_FAILED"
	} else if f.Sync() != nil {
		reason = "PENDING_SYNC_FAILED"
	}
	if e := f.Close(); e != nil && reason == "" {
		reason = "PENDING_CLOSE_FAILED"
	}
	if reason != "" {
		return reason
	}
	// No log bytes change until intent and its directory entry are synced.
	if ops.syncDir(parent) != nil {
		return "PENDING_DIRECTORY_SYNC_FAILED"
	}
	if reason = writeRegistryOutcome(abs, row, ops); reason != "" {
		return reason
	}
	if ops.syncDir(parent) != nil {
		return "REGISTRY_DIRECTORY_SYNC_FAILED"
	}
	if ops.remove(marker) != nil {
		return "PENDING_REMOVE_FAILED"
	}
	if ops.syncDir(parent) != nil {
		return "PENDING_REMOVAL_SYNC_FAILED"
	}
	return ""
}

func writeRegistryOutcome(path string, row regLine, ops registryIO) (reason string) {
	_, before, err := inspectRegistryPath(path, true)
	if err != nil || before != nil && (!before.Mode().IsRegular() || before.Size() > registryMaxBytes) {
		return "REGISTRY_SOURCE_UNSAFE"
	}
	flags := os.O_RDWR | os.O_APPEND
	if before == nil {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := ops.open(path, flags, 0600)
	if err != nil {
		return "REGISTRY_OPEN_FAILED"
	}
	closed := false
	defer func() {
		if !closed {
			if e := f.Close(); e != nil && reason == "" {
				reason = "REGISTRY_CLOSE_FAILED"
			}
		}
	}()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || opened.Size() > registryMaxBytes || before != nil && !os.SameFile(before, opened) {
		return "REGISTRY_SOURCE_CHANGED"
	}
	raw, err := io.ReadAll(io.LimitReader(f, registryMaxBytes+1))
	if err != nil || len(raw) > registryMaxBytes {
		return "REGISTRY_READ_FAILED"
	}
	current, err := f.Stat()
	_, named, namedErr := inspectRegistryPath(path, false)
	if err != nil || namedErr != nil || !os.SameFile(opened, named) || opened.Size() != int64(len(raw)) || opened.Size() != current.Size() || !opened.ModTime().Equal(current.ModTime()) {
		return "REGISTRY_SOURCE_CHANGED"
	}
	b, err := json.Marshal(row)
	if err != nil {
		return "REGISTRY_ENCODE_FAILED"
	}
	b = append(b, '\n')
	// Preserve malformed old bytes and reject any new row the reader would reject.
	if _, err = decodeRegistryHistory(append(append([]byte(nil), raw...), b...), time.Now()); err != nil {
		return "REGISTRY_CONTENT_INVALID"
	}
	n, err := f.Write(b)
	if err != nil || n != len(b) {
		return "REGISTRY_WRITE_FAILED"
	}
	if f.Sync() != nil {
		return "REGISTRY_SYNC_FAILED"
	}
	err = f.Close()
	closed = true
	if err != nil {
		return "REGISTRY_CLOSE_FAILED"
	}
	return ""
}
