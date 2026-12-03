package main

// Snapshot the sources under the order lock. A cancellation can supersede this
// read before planning. Only the observation used by the decision is published.
import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"tradertip/internal/researchstore"
)

func (d *engineDecisionAudit) prepareOpening(statePath string, account *cycleAccountObservation) {
	if d == nil || d.journal == nil || account == nil {
		return
	}
	j := d.journal
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.openingCaptured || j.openingPath == "" || j.closed || j.err != nil {
		return
	}
	doc := runtimeOpeningEvidence{Schema: runtimeOpeningSchema, Session: j.session, AccountObservationID: openingAccountID(*account)}
	remaining := j.limit - j.used
	read := func(path string, optional bool) ([]byte, error) {
		if optional {
			if _, err := os.Lstat(path); os.IsNotExist(err) {
				return []byte{}, nil
			}
		}
		budget := remaining
		if budget > 64<<20 {
			budget = 64 << 20
		}
		if budget <= 0 {
			return nil, fmt.Errorf("opening source budget exceeded")
		}
		raw, err := researchstore.ReadFile(path, int(budget))
		remaining -= int64(len(raw))
		return raw, err
	}
	if statePath == "" {
		doc.Issue = "checkpoint_not_configured"
	} else {
		checkpoint, err := read(statePath, false)
		if err != nil {
			doc.Issue = "original_checkpoint_unavailable"
		} else {
			state, err := decodeEngineCheckpoint(checkpoint)
			if err != nil || state.AccountingVersion < 2 || state.FillJournal == nil || !openingLedgerMatches(state, *account) {
				doc.Issue = "original_checkpoint_does_not_match_account"
			} else {
				doc.Checkpoint = string(checkpoint)
				archive, err := read(statePath+".submissions.jsonl", true)
				if err != nil {
					doc.Issue = "original_submissions_unavailable"
				} else {
					doc.Submissions = string(archive)
				}
				preflights, err := read(statePath+".entry-preflights.jsonl", true)
				if err != nil {
					doc.Issue = "original_preflights_unavailable"
				} else {
					doc.Preflights = string(preflights)
				}
			}
		}
	}
	doc.CapturedAt = time.Now()
	if doc.Issue != "" {
		doc.Checkpoint, doc.Submissions, doc.Preflights = "", "", ""
	}
	raw, err := json.Marshal(doc)
	if err != nil || int64(len(raw)+1) > j.limit-j.used {
		doc.Checkpoint, doc.Submissions, doc.Preflights, doc.Issue = "", "", "", "opening_capture_over_budget"
		raw, _ = json.Marshal(doc)
	}
	account.openingBytes = append(raw, '\n')
}

func (d *engineDecisionAudit) publishOpening(account *cycleAccountObservation) {
	if account == nil || account.openingBytes == nil {
		return
	}
	raw := account.openingBytes
	account.openingBytes = nil
	j := d.journal
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.openingCaptured || j.closed || j.err != nil {
		return
	}
	j.openingCaptured = true
	if int64(len(raw)) > j.limit-j.used {
		j.err = fmt.Errorf("decision opening audit budget exceeded")
		return
	}
	f, err := os.OpenFile(j.openingPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		j.err = fmt.Errorf("decision opening audit creation failed")
		return
	}
	n, writeErr := f.Write(raw)
	syncErr := f.Sync()
	closeErr := f.Close()
	if n != len(raw) || writeErr != nil || syncErr != nil || closeErr != nil {
		j.err = fmt.Errorf("decision opening audit write failed")
		return
	}
	j.used += int64(n)
	account.OpeningID = researchstore.Hash(raw)
}
