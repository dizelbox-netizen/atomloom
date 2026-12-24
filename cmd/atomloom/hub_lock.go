package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const hubLockMaxBytes = 32 << 10

type hubLockPack struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}
type hubDependencyLock struct {
	Schema     int           `json:"schema"`
	Operation  string        `json:"operation"`
	PlanSHA256 string        `json:"plan_sha256"`
	Packs      []hubLockPack `json:"packs"`
}

func hubLockBytes(lock hubDependencyLock) ([]byte, error) {
	raw, e := json.Marshal(lock)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) >= hubLockMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	return append(raw, '\n'), nil
}

func hubBuildLock(ctx context.Context, s al.Snapshot, op string, sources []packs.PinnedSource) (hubDependencyLock, error) {
	var zero hubDependencyLock
	report, prepared, e := packs.PreparePinnedInstall(s, sources)
	if e != nil {
		return zero, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if !report.Ready {
		if len(report.Issues) > 0 {
			return zero, al.Reject(report.Issues[0].Code)
		}
		return zero, al.Reject(al.Conflict)
	}
	p, ok := prepared.Lookup(op)
	if !ok {
		return zero, al.Reject(al.Version)
	}
	if e = p.RequirePure(); e != nil {
		return zero, al.Reject(al.CodeOf(e))
	}
	pins := make(map[string]string, len(report.Dependencies))
	for _, d := range report.Dependencies {
		pins[d.Pack] = d.ManifestSHA256
	}
	lock := hubDependencyLock{Schema: 1, Operation: op, PlanSHA256: p.Hash(), Packs: make([]hubLockPack, 0, len(report.Order))}
	for _, id := range report.Order {
		lock.Packs = append(lock.Packs, hubLockPack{id, pins[id]})
	}
	return lock, nil
}

func hubDecodeLock(raw []byte) (hubDependencyLock, map[string]bool, error) {
	var lock hubDependencyLock
	bad := func() (hubDependencyLock, map[string]bool, error) {
		return hubDependencyLock{}, nil, al.Reject(al.Invalid)
	}
	if json.Unmarshal(raw, &lock) != nil || lock.Schema != 1 || !al.ValidOperationKey(lock.Operation) ||
		!formulaPin(lock.PlanSHA256) || len(lock.Packs) == 0 || len(lock.Packs) > maxHubPacks {
		return bad()
	}
	ids, pins := map[string]bool{}, map[string]bool{}
	for _, p := range lock.Packs {
		if !al.ValidOperationKey(p.ID) || !formulaPin(p.SHA256) || ids[p.ID] || pins[p.SHA256] {
			return bad()
		}
		ids[p.ID], pins[p.SHA256] = true, true
	}
	canonical, e := hubLockBytes(lock)
	if e != nil || !bytes.Equal(raw, canonical) {
		return bad()
	}
	return lock, pins, nil
}

func hubLockCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	var op, lockPath, lockPin string
	verify := args[0] == "verify-hub-lock"
	width := 3
	if verify {
		if len(args) < 5 || !formulaOptionPath(args[1]) || !formulaPin(args[2]) {
			return nil, al.Reject(al.Invalid)
		}
		lockPath, lockPin, args, width = args[1], args[2], args[3:], 2
	} else {
		if len(args) < 5 || !al.ValidOperationKey(args[1]) {
			return nil, al.Reject(al.Invalid)
		}
		op, args = args[1], args[2:]
	}
	if len(args) == 0 || len(args)%width != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(args)/width > maxHubPacks {
		return nil, al.Reject(al.Limit)
	}
	paths := map[string]bool{}
	add := func(p string) bool {
		if !formulaOptionPath(p) || strings.IndexByte(p, 0) >= 0 {
			return false
		}
		abs, e := filepath.Abs(p)
		if e != nil || paths[abs] {
			return false
		}
		paths[abs] = true
		return true
	}
	if verify && !add(lockPath) {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < len(args); i += width {
		if args[i] != "--pack" || !add(args[i+1]) || (!verify && !formulaPin(args[i+2])) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	var expected []byte
	var pins map[string]bool
	if verify {
		raw, e := readHubFile(lockPath, hubLockMaxBytes)
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		if appShadowSHA(raw) != lockPin {
			return nil, al.Reject(al.Conflict)
		}
		lock, p, e := hubDecodeLock(raw)
		if e != nil {
			return nil, e
		}
		if len(args)/width != len(lock.Packs) {
			return nil, al.Reject(al.Conflict)
		}
		expected, pins, op = raw, p, lock.Operation
	}
	return hubResolveLock(ctx, s, op, args, width, expected, pins, lockPin)
}

// hubResolveLock uses the caller-verified lock bytes without reopening its path.
// The caller validates path arguments and, when verifying, the canonical lock.
func hubResolveLock(ctx context.Context, s al.Snapshot, op string, args []string, width int, expected []byte, pins map[string]bool, lockPin string) (any, error) {
	verify := expected != nil
	remaining := int64(resolvedHubTotalBytes)
	sources := make([]packs.PinnedSource, 0, len(args)/width)
	for i := 0; i < len(args); i += width {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, e := readHubFile(args[i+1], min(int64(1<<20), remaining))
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
		remaining -= int64(len(raw))
		var pin string
		if verify {
			pin = appShadowSHA(raw)
			if !pins[pin] {
				return nil, al.Reject(al.Conflict)
			}
			delete(pins, pin)
		} else {
			pin = args[i+2]
		}
		sources = append(sources, packs.PinnedSource{Bytes: raw, SHA256: pin})
	}
	lock, e := hubBuildLock(ctx, s, op, sources)
	if e != nil {
		return nil, e
	}
	raw, e := hubLockBytes(lock)
	if e != nil {
		return nil, e
	}
	if verify {
		if !bytes.Equal(raw, expected) {
			return nil, al.Reject(al.Conflict)
		}
		return al.Inputs{"status": "verified", "sha256": lockPin, "operation": lock.Operation, "plan_sha256": lock.PlanSHA256, "packs": len(lock.Packs)}, nil
	}
	return renderedText(raw), nil
}
