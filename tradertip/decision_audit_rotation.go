package main

import (
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/risk"
)

type decisionAuditParent struct {
	Segment string
	Session string
}

var decisionSegmentPath = regexp.MustCompile(`^segments/[0-9]{4}-[0-9]{2}-[0-9]{2}/[0-9]{6,20}$`)

func (p decisionAuditParent) valid(currentSession string) bool {
	id, err := uuid.Parse(p.Session)
	return err == nil && id != uuid.Nil && id.String() == p.Session && p.Session != currentSession &&
		(p.Segment == "." || decisionSegmentPath.MatchString(p.Segment))
}

// The cycle lock owns rotation and excludes shutdown. mu serializes the
// segment switch with status reads and execution-control appends.
type decisionAuditRotation struct {
	mu                 sync.Mutex
	active             *engineDecisionAudit
	dir, date, segment string
	next               uint64
	pending, closed    bool
	incomplete, missed uint64
}

func (d *engineDecisionAudit) enableRotation(dir string, at time.Time) {
	d.rotation = &decisionAuditRotation{
		active: d, dir: dir, date: decisionAuditDate(at), segment: ".", next: 2,
	}
}

func decisionAuditDate(at time.Time) string {
	return at.In(risk.MSK).Format(time.DateOnly)
}

func (d *engineDecisionAudit) activeSegment() *engineDecisionAudit {
	if d == nil || d.rotation == nil {
		return d
	}
	r := d.rotation
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

// Select once, before any account observation. A failed rollover leaves the
// current segment in place so the next cycle can retry the switch.
func (d *engineDecisionAudit) beginCycle(at time.Time) *engineDecisionAudit {
	if d == nil || d.rotation == nil {
		return d
	}
	r := d.rotation
	current := r.active
	date := decisionAuditDate(at)
	if r.closed || date <= r.date && !current.journal.needsRotation() {
		return current
	}
	date = max(date, r.date)
	segment, next, err := r.openSegment(current, date)
	if err != nil {
		r.mu.Lock()
		r.pending = true
		r.mu.Unlock()
		log.Printf("[decision-audit] не удалось открыть следующий сегмент: %v", err)
		return current
	}
	r.mu.Lock()
	r.active, r.date, r.segment, r.pending = next, date, segment, false
	if err := current.journal.Close(); err != nil {
		r.incomplete++
		log.Printf("[decision-audit] сегмент %s остался неполным: %v", current.journal.session, err)
	}
	r.missed += current.journal.recordingStatus().MissedCycles
	r.mu.Unlock()
	return next
}

func (r *decisionAuditRotation) openSegment(current *engineDecisionAudit, date string) (string, *engineDecisionAudit, error) {
	parent := filepath.Join("segments", date)
	if err := os.MkdirAll(filepath.Join(r.dir, parent), 0700); err != nil {
		return "", nil, err
	}
	segment := path.Join("segments", date, fmt.Sprintf("%06d", r.next))
	r.next++
	dir := filepath.Join(r.dir, filepath.FromSlash(segment))
	parentLink := &decisionAuditParent{Segment: r.segment, Session: current.journal.session}
	journal, err := openDecisionAuditJournal(dir, current.journal.codeID, current.journal.limit, parentLink)
	if err != nil {
		return "", nil, err
	}
	next := &engineDecisionAudit{journal: journal, metadata: current.metadata,
		snapshotLock: current.snapshotLock, parameters: current.parameters}
	if current.books != nil {
		next.books, err = newCandidateBookSampler(dir, current.books.reader, current.books.allowed, current.books.candidateBookSampling)
		if err != nil {
			// Keep a failed attempt unsealed for offline readers.
			journal.err = fmt.Errorf("decision book sampler creation failed")
			_ = journal.Close()
			return "", nil, err
		}
	}
	return segment, next, nil
}

func (j *decisionAuditJournal) needsRotation() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	// Start the next cycle with room for a decision, its parameter sidecar
	// and execution records. A cycle exceeding the budget still fails closed.
	reserve := j.limit / 4
	if reserve > 3*decisionAuditMaxRecord {
		reserve = 3 * decisionAuditMaxRecord
	}
	return j.err != nil || j.used >= j.limit-reserve
}

func (d *engineDecisionAudit) recordingStatus() decisionAuditStatus {
	if d.rotation == nil {
		return d.journal.recordingStatus()
	}
	r := d.rotation
	r.mu.Lock()
	defer r.mu.Unlock()
	status := r.active.journal.recordingStatus()
	status.Segment, status.Session = r.segment, r.active.journal.session
	status.RotationPending, status.IncompleteSegments = r.pending, r.incomplete
	status.MissedCycles += r.missed
	return status
}

func (d *engineDecisionAudit) writeControl(record decisionAuditRecord) error {
	if r := d.rotation; r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return fmt.Errorf("decision audit closed")
		}
		d = r.active
	}
	return d.journal.write(record)
}
