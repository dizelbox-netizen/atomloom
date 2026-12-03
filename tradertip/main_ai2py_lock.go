package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errAI2RunBusy = errors.New("AI2 run already owns the lease")

const ai2LeaseMarker = "lease-v1"

// The lease file stays in place so every caller locks the same file. The
// separate owner file gives the operator a PID and recognizes older runners.
type ai2RunLease struct {
	ownerPath string
	file      *os.File
}

func ai2TryRunLock(path string) (*ai2RunLease, int, error) {
	file, err := ai2OpenRunLease(path + ".lease")
	if err != nil && !errors.Is(err, errAI2RunBusy) {
		return nil, 0, err
	}
	data, readErr := os.ReadFile(path)
	pid, leased := ai2RunOwner(data)
	if errors.Is(err, errAI2RunBusy) {
		return nil, pid, nil
	}
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		file.Close()
		return nil, 0, readErr
	}
	if !leased && ai2ProcessAlive(pid) {
		file.Close()
		return nil, pid, nil
	}
	lease := &ai2RunLease{ownerPath: path, file: file}
	if err := lease.writeOwner(os.Getpid()); err != nil {
		file.Close()
		return nil, 0, err
	}
	return lease, 0, nil
}

func ai2RunOwner(data []byte) (pid int, leased bool) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, false
	}
	pid, _ = strconv.Atoi(fields[0])
	return pid, len(fields) >= 3 && fields[2] == ai2LeaseMarker
}

func (lease *ai2RunLease) writeOwner(pid int) error {
	file, err := os.CreateTemp(filepath.Dir(lease.ownerPath), ".ai2-owner-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := fmt.Fprintf(file, "%d %s %s\n", pid, time.Now().Format(time.RFC3339), ai2LeaseMarker)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), lease.ownerPath)
}

func (lease *ai2RunLease) release() {
	_ = os.Remove(lease.ownerPath)
	// Close the descriptor. An explicit unlock would also unlock the child's
	// inherited descriptor before the child has exited.
	_ = lease.file.Close()
}
