package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
)

// The checkpoint acknowledges exactly these bytes. This is crash consistency,
// not protection against an operator rewriting both the journal and checkpoint.
type fillJournalCursor struct {
	Version int    `json:"version"`
	Bytes   int64  `json:"bytes"`
	SHA256  string `json:"sha256"`
}

type fillCheckpointState struct {
	cursor      fillJournalCursor
	hasher      hash.Hash
	initialized bool
	blocked     bool
}

// Caller holds e.mu (and fillMu during normal execution).
func (e *Engine) blockFillCheckpointLocked(reason string) error {
	e.fillCheckpoint.blocked = true
	e.fillCheckpoint.initialized = true
	e.uncertainExecutionLocked("*", "fill checkpoint: "+reason)
	return fmt.Errorf("fill checkpoint: %s; explicit reconciliation required", reason)
}

func (e *Engine) restoreFillCheckpointLocked(st *engineStateJSON) error {
	if e.fillCheckpoint.initialized { // A hold cannot be cleared by a second restore.
		if e.fillCheckpoint.blocked {
			return fmt.Errorf("fill checkpoint requires reconciliation")
		}
		return nil
	}
	h := sha256.New()
	var size int64
	path := e.statePath + ".fills.jsonl"
	if _, err := readOrderFillJournal(context.Background(), path); err != nil {
		return e.blockFillCheckpointLocked(err.Error())
	}
	f, err := os.Open(path)
	if err != nil && !os.IsNotExist(err) {
		return e.blockFillCheckpointLocked("cannot open journal")
	}
	if err == nil {
		size, err = io.Copy(h, io.LimitReader(f, (64<<20)+1))
		f.Close()
		if err != nil || size > 64<<20 {
			return e.blockFillCheckpointLocked("cannot hash complete journal")
		}
	}
	cursor := fillJournalCursor{Version: 1, Bytes: size, SHA256: hex.EncodeToString(h.Sum(nil))}
	if st != nil && (st.AccountingVersion >= 2 || st.FillJournal != nil) {
		if st.AccountingVersion < 2 || st.FillJournal == nil || *st.FillJournal != cursor {
			return e.blockFillCheckpointLocked("journal differs from acknowledged checkpoint")
		}
	} else if size != 0 {
		return e.blockFillCheckpointLocked("legacy or missing checkpoint has no consumed journal watermark")
	}
	if st == nil {
		// A completed submission can have zero fills. A missing snapshot
		// must not give that account a new order budget or lose a working order.
		info, err := os.Lstat(e.statePath + ".submissions.jsonl")
		if err != nil && !os.IsNotExist(err) {
			return e.blockFillCheckpointLocked("cannot verify submission journal at startup")
		}
		if err == nil && (!info.Mode().IsRegular() || info.Size() != 0) {
			return e.blockFillCheckpointLocked("submission history exists without an engine checkpoint")
		}
	}
	e.fillCheckpoint = fillCheckpointState{cursor: cursor, hasher: h, initialized: true}
	return nil
}

func (e *Engine) ensureFillCheckpointLocked() error {
	if e.fillCheckpoint.blocked {
		return fmt.Errorf("fill checkpoint requires reconciliation")
	}
	if !e.fillCheckpoint.initialized {
		st, err := LoadEngineState(e.statePath)
		if err != nil {
			return e.blockFillCheckpointLocked("cannot read checkpoint")
		}
		// Existing state must first be restored, never overwritten by a fresh engine.
		if st != nil {
			return e.blockFillCheckpointLocked("existing checkpoint was not restored")
		}
		if err := e.restoreFillCheckpointLocked(nil); err != nil {
			return err
		}
	}
	f, err := os.Stat(e.statePath + ".fills.jsonl")
	if os.IsNotExist(err) && e.fillCheckpoint.cursor.Bytes == 0 {
		return nil
	}
	if err != nil || f.Size() != e.fillCheckpoint.cursor.Bytes {
		return e.blockFillCheckpointLocked("journal length changed outside fill transaction")
	}
	return nil
}

func (e *Engine) appendCheckpointedFillLocked(record fillJournalRecord) error {
	if err := e.ensureFillCheckpointLocked(); err != nil {
		return err
	}
	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := appendAccountingBytes(e.statePath+".fills.jsonl", b); err != nil {
		return e.blockFillCheckpointLocked("journal append failed")
	}
	e.fillCheckpoint.hasher.Write(b)
	e.fillCheckpoint.cursor.Bytes += int64(len(b))
	e.fillCheckpoint.cursor.SHA256 = hex.EncodeToString(e.fillCheckpoint.hasher.Sum(nil))
	return nil
}

func (e *Engine) fillRecoveryBlocked() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fillCheckpoint.blocked
}
