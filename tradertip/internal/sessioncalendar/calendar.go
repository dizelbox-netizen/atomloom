// Package sessioncalendar describes immutable, explicitly declared historical
// trading phases. It performs no network I/O and never authorizes broker orders.
package sessioncalendar

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"time"

	"tradertip/internal/strictjson"
)

const Schema = "declared-session-calendar-v1"
const (
	Continuous     = "CONTINUOUS"
	OpeningAuction = "OPENING_AUCTION"
	ClosingAuction = "CLOSING_AUCTION"
	Halt           = "HALT"
	Break          = "BREAK"
	Unknown        = "UNKNOWN"
)

var msk = time.FixedZone("MSK", 3*60*60)

type Phase struct {
	From, Until time.Time
	Mode        string
}
type Record struct {
	Day                     string
	Ticker                  string `json:",omitempty"`
	KnownAt, PublishedAt    time.Time
	SourceURL, SourceSHA256 string
	Phases                  []Phase
}
type Document struct {
	Schema, Board string
	Records       []Record
}

// Calendar owns detached canonical bytes and private indexes. Source references
// are declarations, not signatures or independent proof of point-in-time truth.
type version struct {
	Record
	id string
}
type Calendar struct {
	artifact string
	id       string
	days     map[string][]version
}
type Decision struct {
	Allowed                            bool
	Reason, CalendarID, RecordID, Mode string
	Basis                              string `json:",omitempty"`
	KnownAt, PhaseFrom, PhaseUntil     time.Time
}

// InContinuousPhase checks whether a permitted observation still belongs to
// its continuous phase at the supplied clock.
func (d Decision) InContinuousPhase(at time.Time) bool {
	return d.Allowed && !at.Before(d.PhaseFrom) && at.Before(d.PhaseUntil)
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

var validTicker = regexp.MustCompile(`^[A-Z0-9._-]{1,32}$`)

func Parse(raw []byte) (*Calendar, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid session calendar")
	}
	var d Document
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || d.Schema != Schema || d.Board != "TQBR" || d.Records == nil || len(d.Records) > 5000 {
		return nil, fmt.Errorf("session calendar schema rejected")
	}
	for i := range d.Records {
		r := &d.Records[i]
		day, e := time.ParseInLocation("2006-01-02", r.Day, msk)
		u, ue := url.Parse(r.SourceURL)
		hash, he := hex.DecodeString(r.SourceSHA256)
		if e != nil || day.Format("2006-01-02") != r.Day || r.Ticker != "" && !validTicker.MatchString(r.Ticker) || r.KnownAt.IsZero() || r.PublishedAt.IsZero() || r.KnownAt.Before(r.PublishedAt) ||
			ue != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(r.SourceURL) > 2048 || he != nil || len(hash) != 32 || hex.EncodeToString(hash) != r.SourceSHA256 || len(r.Phases) > 64 {
			return nil, fmt.Errorf("session calendar record rejected")
		}
		r.KnownAt, r.PublishedAt = r.KnownAt.UTC(), r.PublishedAt.UTC()
		for j := range r.Phases {
			p := &r.Phases[j]
			p.From, p.Until = p.From.UTC(), p.Until.UTC()
			if p.From.Before(day) || p.Until.After(day.AddDate(0, 0, 1)) || !p.Until.After(p.From) || p.From.Second() != 0 || p.From.Nanosecond() != 0 || p.Until.Second() != 0 || p.Until.Nanosecond() != 0 ||
				(p.Mode != Continuous && p.Mode != OpeningAuction && p.Mode != ClosingAuction && p.Mode != Halt && p.Mode != Break && p.Mode != Unknown) ||
				(j > 0 && (p.From.Before(r.Phases[j-1].Until) || p.From.Equal(r.Phases[j-1].Until) && p.Mode == r.Phases[j-1].Mode)) {
				return nil, fmt.Errorf("invalid, overlapping or redundant session phases")
			}
		}
	}
	sort.Slice(d.Records, func(i, j int) bool {
		a, b := d.Records[i], d.Records[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Ticker != b.Ticker {
			return a.Ticker < b.Ticker
		}
		return a.KnownAt.Before(b.KnownAt)
	})
	days := map[string][]version{}
	for _, r := range d.Records {
		key := r.Day + "|" + r.Ticker
		rows := days[key]
		if len(rows) > 0 && rows[len(rows)-1].KnownAt.Equal(r.KnownAt) {
			return nil, fmt.Errorf("ambiguous session calendar version")
		}
		b, _ := json.Marshal(r)
		days[key] = append(rows, version{r, digest(b)})
	}
	canonical, e := json.Marshal(d)
	if e != nil || len(canonical) > 1<<20 {
		return nil, fmt.Errorf("session calendar exceeds budget")
	}
	return &Calendar{artifact: string(canonical), id: digest(canonical), days: days}, nil
}

func (c *Calendar) Artifact() []byte {
	if c == nil {
		return nil
	}
	return []byte(c.artifact)
}
func (c *Calendar) ID() string {
	if c == nil {
		return ""
	}
	return c.id
}
func (c *Calendar) MarshalJSON() ([]byte, error) {
	if c == nil {
		return []byte("null"), nil
	}
	return c.Artifact(), nil
}
func (c *Calendar) UnmarshalJSON(raw []byte) error {
	if c == nil {
		return fmt.Errorf("nil session calendar target")
	}
	parsed, e := Parse(raw)
	if e != nil {
		return e
	}
	*c = *parsed
	return nil
}

func (c *Calendar) record(ticker string, begin, known time.Time) (*Record, Decision) {
	d := Decision{Reason: "calendar_missing"}
	if c == nil {
		return nil, d
	}
	d.CalendarID = c.id
	if begin.IsZero() || known.IsZero() || known.Before(begin) {
		d.Reason = "calendar_invalid_clock"
		return nil, d
	}
	rows := c.days[begin.In(msk).Format("2006-01-02")+"|"+ticker]
	if len(rows) == 0 {
		d.Reason = "calendar_day_unknown"
		return nil, d
	}
	n := sort.Search(len(rows), func(i int) bool { return rows[i].KnownAt.After(known) })
	if n == 0 {
		d.Reason = "calendar_not_yet_known"
		return nil, d
	}
	r := &rows[n-1]
	d.RecordID = r.id
	d.KnownAt = r.KnownAt
	return &r.Record, d
}

// Window is half-open. A complete execution window must lie in one declared
// continuous phase. At admission 'known' may equal begin; at confirmation it
// must be the actual observation clock, so late halt information can deny a fill.
func (c *Calendar) Window(begin, end, known time.Time) Decision {
	return c.WindowFor("", begin, end, known)
}

// PlannedBoardOpening returns the first continuous phase for the MSK date in
// the board declaration available at asOf. It is for preparation, independently
// of the execution window checks.
func (c *Calendar) PlannedBoardOpening(asOf time.Time) time.Time {
	return c.boardOpeningAfter(asOf, time.Time{})
}

// NextBoardOpening returns the next continuous phase in the board schedule
// available at asOf. Callers must still check the session at that time.
func (c *Calendar) NextBoardOpening(asOf time.Time) time.Time {
	return c.boardOpeningAfter(asOf, asOf)
}

// DeclaredContinuousFor returns the chartable periods in a declaration known
// at asOf. Later periods describe the schedule only.
func (c *Calendar) DeclaredContinuousFor(ticker string, day, asOf time.Time) []Phase {
	if day.IsZero() {
		return nil
	}
	local := day.In(msk)
	day = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, msk)
	board, _ := c.record("", day, asOf)
	var instrument *Record
	if ticker != "" {
		instrument, _ = c.record(ticker, day, asOf)
	}
	if board == nil {
		board, instrument = instrument, nil
	}
	if board == nil {
		return nil
	}
	var result []Phase
	for _, phase := range board.Phases {
		if phase.Mode != Continuous {
			continue
		}
		if instrument == nil {
			result = append(result, phase)
			continue
		}
		for _, specific := range instrument.Phases {
			if specific.Mode != Continuous {
				continue
			}
			from, until := phase.From, phase.Until
			if specific.From.After(from) {
				from = specific.From
			}
			if specific.Until.Before(until) {
				until = specific.Until
			}
			if until.After(from) {
				result = append(result, Phase{From: from, Until: until, Mode: Continuous})
			}
		}
	}
	return result
}

func (c *Calendar) boardOpeningAfter(asOf, after time.Time) time.Time {
	record, _ := c.record("", asOf, asOf)
	if record != nil {
		for _, phase := range record.Phases {
			if phase.Mode == Continuous && phase.From.After(after) {
				return phase.From
			}
		}
	}
	return time.Time{}
}

func (c *Calendar) scopedWindow(ticker string, begin, end, known time.Time, observed bool) Decision {
	r, d := c.record(ticker, begin, known)
	if r == nil {
		return d
	}
	if !end.After(begin) || (!observed && known.After(end)) || (observed && end.After(known)) {
		d.Reason = "calendar_invalid_window"
		return d
	}
	for _, p := range r.Phases {
		if !begin.Before(p.From) && begin.Before(p.Until) {
			d.Mode, d.PhaseFrom, d.PhaseUntil = p.Mode, p.From, p.Until
			if p.Mode != Continuous {
				d.Reason = "calendar_mode_unsupported"
				return d
			}
			if end.After(p.Until) {
				d.Reason = "calendar_window_crosses_phase"
				return d
			}
			d.Allowed, d.Reason = true, ""
			return d
		}
	}
	d.Reason = "calendar_closed"
	return d
}

// Board and instrument-specific known declarations are intersected. A stale
// instrument declaration cannot reopen a board-wide halt. Future declarations
// do not affect decisions before their KnownAt.
func (c *Calendar) WindowFor(ticker string, begin, end, known time.Time) Decision {
	return c.windowFor(ticker, begin, end, known, false)
}

// ObservationFor describes an already closed window using only declarations
// available as-of. It is for historical feature construction, never permission
// to execute an order retroactively. WindowFor retains its execution contract.
func (c *Calendar) ObservationFor(ticker string, begin, end, asof time.Time) Decision {
	d := c.windowFor(ticker, begin, end, asof, true)
	d.Basis = "closed_window_asof_declaration"
	return d
}

func (c *Calendar) windowFor(ticker string, begin, end, known time.Time, observed bool) Decision {
	base := c.scopedWindow("", begin, end, known, observed)
	if ticker == "" {
		return base
	}
	specific := c.scopedWindow(ticker, begin, end, known, observed)
	if base.RecordID == "" {
		if specific.RecordID != "" {
			return specific
		}
		if base.Reason == "calendar_day_unknown" && specific.Reason == "calendar_not_yet_known" {
			return specific
		}
		return base
	}
	if specific.RecordID == "" {
		return base
	}
	if !base.Allowed {
		return base
	}
	if !specific.Allowed {
		return specific
	}
	base.RecordID = digest([]byte(base.RecordID + "|" + specific.RecordID))
	if specific.KnownAt.After(base.KnownAt) {
		base.KnownAt = specific.KnownAt
	}
	if specific.PhaseFrom.After(base.PhaseFrom) {
		base.PhaseFrom = specific.PhaseFrom
	}
	if specific.PhaseUntil.Before(base.PhaseUntil) {
		base.PhaseUntil = specific.PhaseUntil
	}
	return base
}

func (c *Calendar) Entry(begin, end, known time.Time, lead time.Duration) Decision {
	return c.EntryFor("", begin, end, known, lead)
}
func (c *Calendar) EntryFor(ticker string, begin, end, known time.Time, lead time.Duration) Decision {
	d := c.WindowFor(ticker, begin, end, known)
	if !d.Allowed {
		return d
	}
	if lead < 0 || !begin.Before(d.PhaseUntil.Add(-lead)) {
		d.Allowed = false
		d.Reason = "calendar_entry_cutoff"
	}
	return d
}

func (c *Calendar) ExitDue(at, known time.Time, lead time.Duration) bool {
	return c.ExitDueFor("", at, known, lead)
}
func (c *Calendar) ExitDueFor(ticker string, at, known time.Time, lead time.Duration) bool {
	d := c.WindowFor(ticker, at, at.Add(time.Nanosecond), known)
	return !d.Allowed || lead < 0 || !at.Before(d.PhaseUntil.Add(-lead))
}

// HasInstrumentRecord reports whether an explicit instrument declaration was
// known at the requested time. A board-wide schedule alone cannot establish
// eligibility for a session restricted to a subset of shares.
func (c *Calendar) HasInstrumentRecord(ticker string, at time.Time) bool {
	if ticker == "" {
		return false
	}
	record, _ := c.record(ticker, at, at)
	return record != nil
}
