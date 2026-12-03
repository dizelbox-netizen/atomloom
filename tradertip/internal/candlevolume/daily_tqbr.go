package candlevolume

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

const dailyLotRetry = time.Minute
const cachedDailyPolicies = 4

var lotCalendarZone = time.FixedZone("MSK", 3*60*60)

type cachedLotDate struct {
	snapshot *marketmeta.Snapshot
	retryAt  time.Time
}

// DailyTQBRSandbox selects the dated official lot files before the broker
// request. An adapter pins exact metadata bytes for the entire observation.
type DailyTQBRSandbox struct {
	source    Source
	codeID    string
	directory string
	client    marketmeta.HTTPDoer
	record    Recorder
	gate      chan struct{}
	dates     map[time.Time]cachedLotDate
	adapters  map[string]*Adapter
}

func NewDailyTQBRSandbox(source Source, codeID, directory string, client marketmeta.HTTPDoer, record Recorder) (*DailyTQBRSandbox, error) {
	base, err := NewSandbox(source, codeID, nil, record)
	if err != nil {
		return nil, err
	}
	if err := storePath(directory); err != nil {
		return nil, err
	}
	return &DailyTQBRSandbox{
		source: source, codeID: codeID, directory: directory, client: client, record: record,
		gate: make(chan struct{}, 1), dates: make(map[time.Time]cachedLotDate),
		adapters: map[string]*Adapter{"": base},
	}, nil
}

func (s *DailyTQBRSandbox) Candles(ctx context.Context, ticker string, minutes int, from, through time.Time) ([]moex.Candle, error) {
	batch, err := s.ReadBatch(ctx, ticker, minutes, from, through)
	return batch.Candles, err
}

// PrepareMetadata loads the same dated lot files that a candle read would use.
// It neither asks the broker for candles nor writes an observation receipt.
func (s *DailyTQBRSandbox) PrepareMetadata(ctx context.Context, from, through time.Time) error {
	if s == nil || ctx == nil || from.IsZero() || !through.After(from) {
		return &Error{Reason: "sandbox_volume_request_invalid"}
	}
	if s.source.Live() {
		return &Error{Reason: "sandbox_volume_live_forbidden"}
	}
	if now := time.Now(); through.After(now) {
		through = now
	}
	adapter, err := s.forWindow(ctx, from, through)
	if err != nil {
		return err
	}
	date := lotCalendarDate(through.Add(-time.Nanosecond))
	if !slices.ContainsFunc(adapter.metadata, func(snapshot *marketmeta.Snapshot) bool {
		return snapshot.Info().EffectiveFrom.Equal(date)
	}) {
		return &Error{Reason: "sandbox_volume_daily_metadata_unavailable"}
	}
	return nil
}

func (s *DailyTQBRSandbox) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (Batch, error) {
	if s == nil || ctx == nil || !tickerPattern.MatchString(ticker) || (minutes != 1 && minutes != 5 && minutes != 15) ||
		from.IsZero() || !through.After(from) {
		return Batch{}, &Error{Reason: "sandbox_volume_request_invalid"}
	}
	if s.source.Live() {
		return Batch{}, &Error{Reason: "sandbox_volume_live_forbidden"}
	}
	adapter, err := s.forWindow(ctx, from, through)
	if err != nil {
		return Batch{}, err
	}
	return adapter.ReadBatch(ctx, ticker, minutes, from, through)
}

func lotCalendarDate(at time.Time) time.Time {
	at = at.In(lotCalendarZone)
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, lotCalendarZone)
}

func (s *DailyTQBRSandbox) forWindow(ctx context.Context, from, through time.Time) (*Adapter, error) {
	if now := time.Now(); through.After(now) {
		through = now
	}
	if !through.After(from) {
		return nil, &Error{Reason: "sandbox_volume_request_invalid"}
	}
	first, last := lotCalendarDate(from), lotCalendarDate(through.Add(-time.Nanosecond))
	if !last.Before(first.AddDate(0, 0, maxMetadataSnapshots)) {
		return nil, &Error{Reason: "sandbox_volume_metadata_budget"}
	}
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	var metadata []*marketmeta.Snapshot
	var ids strings.Builder
	for date := first; !date.After(last); date = date.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := s.dates[date]
		if entry.snapshot == nil && !time.Now().Before(entry.retryAt) {
			entry.snapshot = s.readDate(ctx, date)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entry.retryAt = time.Now().Add(dailyLotRetry)
			if len(s.dates) >= maxMetadataSnapshots {
				for old := range s.dates {
					if old.Before(first) || old.After(last) {
						delete(s.dates, old)
						break
					}
				}
			}
			s.dates[date] = entry
		}
		if entry.snapshot != nil {
			metadata = append(metadata, entry.snapshot)
			ids.WriteString(entry.snapshot.Info().ID)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := ids.String()
	if adapter := s.adapters[key]; adapter != nil {
		return adapter, nil
	}
	adapter, err := NewSandbox(s.source, s.codeID, metadata, s.record)
	if err == nil {
		if len(s.adapters) >= cachedDailyPolicies {
			clear(s.adapters)
		}
		s.adapters[key] = adapter
	}
	return adapter, err
}

func (s *DailyTQBRSandbox) readDate(ctx context.Context, date time.Time) *marketmeta.Snapshot {
	day := date.Format(time.DateOnly)
	path := filepath.Join(s.directory, day+".json")
	if err := storePath(path); err != nil {
		return nil
	}
	if raw, err := researchstore.ReadFile(path, marketmeta.MaxArtifactBytes); err == nil {
		snapshot, parseErr := marketmeta.Parse(raw)
		if parseErr == nil && validLotDate(snapshot, date) {
			return snapshot
		}
	}
	snapshot, err := marketmeta.FetchDailyTQBR(ctx, s.client, day)
	if err != nil || !validLotDate(snapshot, date) || ctx.Err() != nil {
		return nil
	}
	if err := durablefile.Write(path, snapshot.Artifact(), 0600); err != nil {
		return nil
	}
	return snapshot
}

func validLotDate(snapshot *marketmeta.Snapshot, date time.Time) bool {
	if snapshot == nil {
		return false
	}
	info := snapshot.Info()
	return info.Kind == marketmeta.DailyTQBRKind && info.EffectiveFrom.Equal(date) &&
		info.EffectiveUntil.Equal(date.AddDate(0, 0, 1)) && !info.CapturedAt.After(time.Now())
}
