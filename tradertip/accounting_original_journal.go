package main

// Original independent hold rows. Legacy inputs remain explicitly legacy;
// neither a prefix nor its replay establishes checkpoint/epoch authenticity.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strictjson"
)

const accountingOriginalSchema = "original-accounting-holds-v1"
const maxAccountingOriginalBytes = 16 << 20
const maxAccountingOriginalRecords = 10000
const maxAccountingOriginalRow = 128 << 10
const accountingSourceUnknownReason = "independent hold source unavailable; reconcile orders and positions"

type accountingOriginalJournal struct {
	path                    string
	raw                     []byte
	records, native, legacy int
	latest                  time.Time
	state                   *accountingSafetyState
	adaptiveResolution      *adaptiveAttributionResolution
	startupReadResolution   *startupReadResolution
	exists, failed          bool
}

type accountingOriginalRef struct {
	Schema, PrefixSHA256, StateSHA256 string
	Bytes, Records, Native, Legacy    int
	LatestAt                          time.Time
	Durable                           bool
}

func emptyAccountingSafety() *accountingSafetyState {
	return &accountingSafetyState{Version: 1, Issues: map[string]string{}, Uncertain: map[string]bool{}}
}

func copyAccountingSafety(s *accountingSafetyState) *accountingSafetyState {
	out := emptyAccountingSafety()
	out.AdaptiveResolution = s.AdaptiveResolution
	out.StartupReadResolution = s.StartupReadResolution
	for ticker, reason := range s.Issues {
		out.Issues[ticker] = reason
	}
	for ticker, flag := range s.Uncertain {
		out.Uncertain[ticker] = flag
	}
	if len(s.QuantityResolutions) > 0 {
		out.QuantityResolutions = copyQuantityResolutions(s.QuantityResolutions)
	}
	return out
}

func accountingHoldDigest(row accountingHold) string {
	row.Digest = ""
	raw, _ := json.Marshal(row)
	return adaptiveSourceHash(raw)
}

func validateAccountingHold(row accountingHold) error {
	if strings.TrimSpace(row.Ticker) == "" || len(row.Ticker) > 128 || strings.TrimSpace(row.Reason) == "" || len(row.Reason) > 8192 || len(row.Cause) > 8192 {
		return fmt.Errorf("invalid independent hold input")
	}
	if row.Version == 1 && (!row.Uncertain && row.Cause != "" || row.Uncertain && row.Cause == "") {
		return fmt.Errorf("native independent hold cause differs from operation")
	}
	if row.Version != 2 && row.Resolution != nil || row.Version == 2 &&
		(row.Uncertain || row.Cause != "" || row.Resolution == nil || validateQuantityReconciliation(*row.Resolution, row.Ticker, row.At) != nil) {
		return fmt.Errorf("invalid typed quantity-resolution event")
	}
	if row.Version != 3 && row.AdaptiveResolution != nil || row.Version == 3 &&
		(row.AdaptiveResolution == nil || row.Uncertain || row.Cause != "" || row.Sequence != 2 ||
			row.Ticker != "*" || row.Reason != adaptiveReviewReason || row.AdaptiveResolution.CompletedAt.After(row.At) ||
			row.At.Sub(row.AdaptiveResolution.StartedAt) > broker.AccountSnapshotTTL ||
			row.AdaptiveResolution.verify(context.Background()) != nil) {
		return fmt.Errorf("invalid adaptive attribution resolution event")
	}
	if row.Version != 4 && row.StartupReadResolution != nil || row.Version == 4 &&
		(row.StartupReadResolution == nil || row.Uncertain || row.Cause != "" || row.Ticker != "*" || !startupReadHoldReason(row.Reason) ||
			!decisionValidHash(row.StartupReadResolution.IncidentDigest) || row.StartupReadResolution.Evidence.CompletedAt.After(row.At) ||
			row.At.Sub(row.StartupReadResolution.Evidence.StartedAt) > broker.AccountSnapshotTTL ||
			row.StartupReadResolution.Evidence.verify(context.Background()) != nil) {
		return fmt.Errorf("invalid startup-read resolution event")
	}
	return nil
}

func applyAccountingHold(s *accountingSafetyState, row accountingHold) error {
	if row.Version == 4 {
		if len(s.Issues) != 1 || len(s.Uncertain) != 1 || s.Issues["*"] != row.Reason || !s.Uncertain["*"] ||
			row.Sequence <= s.StartupReadResolution {
			return fmt.Errorf("startup-read resolution has no matching isolated hold")
		}
		delete(s.Issues, "*")
		delete(s.Uncertain, "*")
		s.StartupReadResolution = row.Sequence
		return nil
	}
	if row.Version == 3 {
		if s.Issues["*"] != adaptiveReviewReason || len(s.Issues) != 1 || len(s.Uncertain) != 0 || s.AdaptiveResolution != 0 {
			return fmt.Errorf("adaptive resolution has no matching isolated hold")
		}
		delete(s.Issues, "*")
		s.AdaptiveResolution = row.Sequence
		return nil
	}
	if row.Version >= 1 && s.Issues[row.Ticker] != "" && s.Issues[row.Ticker] != row.Reason {
		return fmt.Errorf("native hold rewrote its original latched reason")
	}
	if row.Version == 2 {
		if !s.Uncertain[row.Ticker] || s.Issues[row.Ticker] == "" {
			return fmt.Errorf("quantity resolution has no preceding incident")
		}
		delete(s.Uncertain, row.Ticker)
		if s.QuantityResolutions == nil {
			s.QuantityResolutions = map[string]int{}
		}
		s.QuantityResolutions[row.Ticker] = row.Sequence
	}
	s.Issues[row.Ticker] = row.Reason
	if row.Uncertain {
		s.Uncertain[row.Ticker] = true
	}
	return nil
}

func parseAccountingOriginal(raw []byte) (*accountingOriginalJournal, error) {
	bad := func() (*accountingOriginalJournal, error) {
		return nil, fmt.Errorf("invalid, incomplete or over-budget independent hold journal")
	}
	if len(raw) > maxAccountingOriginalBytes || len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return bad()
	}
	j := &accountingOriginalJournal{raw: append([]byte(nil), raw...), state: emptyAccountingSafety()}
	hasher := sha256.New()
	consumed := 0
	lines := bytes.Split(raw, []byte{'\n'})
	for _, line := range lines[:len(lines)-1] {
		var row accountingHold
		var shape any
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if j.records >= maxAccountingOriginalRecords || len(line) > maxAccountingOriginalRow ||
			strictjson.Check(line) != nil || decoder.Decode(&row) != nil || json.Unmarshal(line, &shape) != nil ||
			!engineStateNullShape(shape, reflect.TypeOf(row)) || validateAccountingHold(row) != nil {
			return bad()
		}
		switch row.Version {
		case 0:
			if j.native != 0 || row.Sequence != 0 || row.Previous != "" || row.Digest != "" || row.Cause != "" {
				return bad()
			}
			j.legacy++
		case 1, 2, 3, 4:
			canonical, err := json.Marshal(row)
			if err != nil || !bytes.Equal(canonical, line) || row.Sequence != j.records+1 ||
				row.Previous != hex.EncodeToString(hasher.Sum(nil)) || row.Digest != accountingHoldDigest(row) ||
				row.At.IsZero() || !j.latest.IsZero() && row.At.Before(j.latest) || !row.Uncertain && row.Cause != "" || row.Uncertain && row.Cause == "" {
				return bad()
			}
			j.native++
		default:
			return bad()
		}
		if row.Version == 2 && !quantityResolutionCausesMatchVersion(raw[:consumed], row.Ticker, row.Resolution.Version) {
			return bad()
		}
		if row.Version == 3 {
			if j.native != 2 || j.legacy != 0 {
				return bad()
			}
			j.adaptiveResolution = row.AdaptiveResolution
		}
		if row.Version == 4 {
			if !startupReadMatchesPrefix(j, raw[:consumed], row) {
				return bad()
			}
			j.startupReadResolution = row.StartupReadResolution
		}
		if applyAccountingHold(j.state, row) != nil {
			return bad()
		}
		if row.At.After(j.latest) {
			j.latest = row.At
		}
		j.records++
		hasher.Write(line)
		hasher.Write([]byte{'\n'})
		consumed += len(line) + 1
	}
	if validateAccountingSafetyState(j.state) != nil {
		return bad()
	}
	return j, nil
}

func accountingOriginalPathOwned(path string) bool {
	if !adaptiveSourcePathAllowed(path) {
		return false
	}
	for parent := filepath.Dir(path); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		if info, err := os.Lstat(parent); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func readAccountingOriginal(path string) (*accountingOriginalJournal, error) {
	if !accountingOriginalPathOwned(path) {
		return nil, fmt.Errorf("independent hold source path is restricted or not owned")
	}
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		j, _ := parseAccountingOriginal(nil)
		j.path = path
		return j, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Size() > maxAccountingOriginalBytes {
		return nil, fmt.Errorf("independent hold source unavailable or nonregular")
	}
	raw, err := readEngineCheckpoint(path)
	if err != nil || len(raw) > maxAccountingOriginalBytes {
		return nil, fmt.Errorf("independent hold source changed or exceeded budget")
	}
	j, err := parseAccountingOriginal(raw)
	if err != nil {
		return nil, err
	}
	j.path, j.exists = path, true
	return j, nil
}

// Unknown source content may contain an uncertain broker order. Do not append
// an error to that very source or turn it into a financial-only reduction grant.
func (e *Engine) latchAccountingSourceUnknownLocked() {
	if e.accountingIssues == nil {
		e.accountingIssues = map[string]string{}
	}
	if e.uncertainTickers == nil {
		e.uncertainTickers = map[string]bool{}
	}
	if e.accountingIssues["*"] == "" {
		e.accountingIssues["*"] = accountingSourceUnknownReason
	}
	e.uncertainTickers["*"] = true
}

func (e *Engine) mergeOriginalAccountingLocked(j *accountingOriginalJournal) {
	_ = e.restoreAccountingSafetyLocked(&engineStateJSON{AccountingSafety: j.state})
}

func (e *Engine) ensureAccountingOriginalLocked() *accountingOriginalJournal {
	path := ""
	if e.statePath != "" {
		path = e.statePath + ".holds.jsonl"
	}
	if j := e.accountingOriginal; j != nil {
		if j.path != path {
			j.failed = true
			e.latchAccountingSourceUnknownLocked()
		}
		return j
	}
	var j *accountingOriginalJournal
	var err error
	if path == "" {
		j, err = parseAccountingOriginal(nil)
	} else {
		j, err = readAccountingOriginal(path)
	}
	if err != nil {
		j = &accountingOriginalJournal{path: path, state: emptyAccountingSafety(), failed: true}
		e.latchAccountingSourceUnknownLocked()
	}
	e.accountingOriginal = j
	if !j.failed {
		e.mergeOriginalAccountingLocked(j)
	}
	return j
}

func (e *Engine) reloadAccountingOriginalLocked() {
	previous := e.accountingOriginal
	if previous == nil {
		e.ensureAccountingOriginalLocked()
		return
	}
	if e.statePath == "" {
		return
	}
	j, err := readAccountingOriginal(e.statePath + ".holds.jsonl")
	if err != nil || j.path != previous.path || !bytes.HasPrefix(j.raw, previous.raw) {
		previous.failed = true
		e.latchAccountingSourceUnknownLocked()
		return
	}
	j.failed = previous.failed
	e.accountingOriginal = j
	e.mergeOriginalAccountingLocked(j)
}

func (e *Engine) appendOriginalAccountingLocked(row accountingHold) error {
	j := e.ensureAccountingOriginalLocked()
	if j.failed {
		return fmt.Errorf("original independent hold source is unavailable")
	}
	row.Version = 1
	if row.Resolution != nil {
		row.Version = 2
	}
	if row.AdaptiveResolution != nil {
		row.Version = 3
	}
	if row.StartupReadResolution != nil {
		row.Version = 4
	}
	row.Sequence, row.Previous = j.records+1, adaptiveSourceHash(j.raw)
	row.Digest = accountingHoldDigest(row)
	raw, err := json.Marshal(row)
	next := copyAccountingSafety(j.state)
	if err != nil || validateAccountingHold(row) != nil || row.At.IsZero() || row.At.Before(j.latest) ||
		j.records >= maxAccountingOriginalRecords || len(raw) > maxAccountingOriginalRow || len(j.raw)+len(raw)+1 > maxAccountingOriginalBytes ||
		row.Version == 2 && !quantityResolutionCausesMatchVersion(j.raw, row.Ticker, row.Resolution.Version) ||
		row.Version == 4 && !startupReadMatchesPrefix(j, j.raw, row) ||
		applyAccountingHold(next, row) != nil || validateAccountingSafetyState(next) != nil {
		j.failed = true
		return fmt.Errorf("original independent hold event invalid or over budget")
	}
	raw = append(raw, '\n')
	if j.path != "" {
		if err := writeAdaptiveSource(j.path, raw, j.raw, !j.exists); err != nil {
			j.failed = true
			return fmt.Errorf("original independent hold append incomplete or unavailable")
		}
		j.exists = true
	}
	j.raw, j.state = append(j.raw, raw...), next
	if row.AdaptiveResolution != nil {
		j.adaptiveResolution = row.AdaptiveResolution
	}
	if row.StartupReadResolution != nil {
		j.startupReadResolution = row.StartupReadResolution
	}
	j.records++
	j.native++
	j.latest = row.At
	return nil
}

func (j *accountingOriginalJournal) reference() *accountingOriginalRef {
	state, _ := json.Marshal(j.state)
	return &accountingOriginalRef{Schema: accountingOriginalSchema, PrefixSHA256: adaptiveSourceHash(j.raw),
		StateSHA256: adaptiveSourceHash(state), Bytes: len(j.raw), Records: j.records, Native: j.native,
		Legacy: j.legacy, LatestAt: j.latest, Durable: j.path != "" && j.exists}
}

func (e *Engine) accountingOriginalEvidence() ([]byte, *accountingOriginalRef, error) {
	e.mu.Lock()
	j := e.accountingOriginal
	if j == nil || j.failed {
		e.mu.Unlock()
		return nil, nil, fmt.Errorf("original independent hold source unavailable")
	}
	raw, ref, path := append([]byte(nil), j.raw...), j.reference(), j.path
	e.mu.Unlock()
	if path != "" {
		actual, err := readAccountingOriginal(path)
		if err != nil || !bytes.HasPrefix(actual.raw, raw) {
			e.mu.Lock()
			j.failed = true
			e.latchAccountingSourceUnknownLocked()
			e.mu.Unlock()
			return nil, nil, fmt.Errorf("durable independent hold prefix differs")
		}
	}
	return raw, ref, nil
}
