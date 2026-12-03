package tune

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/durablefile"
)

// A persisted denial has no public reset method. Mode changes and recovery of
// summary metrics cannot authorize new risk or a replacement trading policy.
type EntryHoldState struct {
	Version       int    `json:"version"`
	ID            string `json:"id"`
	At            string `json:"at"`
	Reason        string `json:"reason"`
	PolicyVersion int    `json:"policyVersion"`
	LedgerSHA256  string `json:"ledgerSHA256,omitempty"`
}

func entryHoldID(h EntryHoldState) string { h.ID = ""; return historicalConfigHash(h) }

func validateEntryHold(h *EntryHoldState) error {
	if h == nil || h.Version != 1 || strings.TrimSpace(h.Reason) == "" || h.PolicyVersion < 0 || h.ID != entryHoldID(*h) {
		return fmt.Errorf("invalid entry safety hold")
	}
	if _, err := time.Parse(time.RFC3339Nano, h.At); err != nil {
		return fmt.Errorf("invalid entry hold timestamp")
	}
	if h.LedgerSHA256 != "" && !validHistoricalHash(h.LedgerSHA256) {
		return fmt.Errorf("invalid entry hold ledger fingerprint")
	}
	return nil
}

func readEntryHold(path string) (*EntryHoldState, error) {
	info, statErr := os.Lstat(path)
	if os.IsNotExist(statErr) {
		return nil, nil
	}
	if statErr != nil {
		return nil, statErr
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("entry hold is not a regular file")
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var h *EntryHoldState
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, err
	}
	if err := validateEntryHold(h); err != nil {
		return nil, err
	}
	return h, nil
}

func LoadEntryHold(dataDir string) (*EntryHoldState, error) {
	return readEntryHold(filepath.Join(dataDir, "tune", "entry-hold.json"))
}

func (p *LiveProvider) entryHoldPath() string {
	return filepath.Join(filepath.Dir(p.tblPath), "entry-hold.json")
}

func (p *LiveProvider) recordEntryHoldLocked(reason string) error {
	if p.tbl.EntryHold == nil {
		h := &EntryHoldState{Version: 1, At: time.Now().UTC().Format(time.RFC3339Nano), Reason: reason, PolicyVersion: p.tbl.Version, LedgerSHA256: p.tbl.LedgerSHA256}
		h.ID = entryHoldID(*h)
		p.tbl.EntryHold = h
	}
	// A pre-existing hold wins. It is never replaced with an empty or weaker
	// state; an unreadable marker is an error, not evidence of permission.
	old, err := readEntryHold(p.entryHoldPath())
	if err == nil && old != nil {
		p.tbl.EntryHold = old
		p.entryHoldErr = nil
		return nil
	}
	if err == nil {
		var b []byte
		b, err = json.Marshal(p.tbl.EntryHold)
		if err == nil {
			err = durablefile.Write(p.entryHoldPath(), b, 0600)
		}
	}
	p.entryHoldErr = err
	p.dirty = true
	return err
}

func (p *LiveProvider) entryBlockReasonLocked() string {
	if p.entryHoldErr != nil {
		return "entry safety hold cannot be persisted: " + p.entryHoldErr.Error()
	}
	if p.tbl.EntryHold != nil {
		return p.tbl.EntryHold.Reason
	}
	if p.tbl.Sustain != nil && p.tbl.Sustain.Degraded {
		if p.tbl.Sustain.Reason != "" {
			return p.tbl.Sustain.Reason
		}
		return "policy requires independent revalidation"
	}
	return ""
}

// EntryBlockReason is read at the final submission boundary, including manual
// and agent requests. It is independent of the tuning mode and affects entries
// only; reducing existing positions remains available.
func (p *LiveProvider) EntryBlockReason() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.entryBlockReasonLocked()
}
