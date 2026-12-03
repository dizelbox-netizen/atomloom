package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const dailyRawFileLimit = 10000

// ArchivedDayObservation identifies one stored civil day for scheduling.
// The research job still validates every row and captures source hashes.
type ArchivedDayObservation struct {
	RawDayObservation
	Day          time.Time
	ArchiveID    string
	ArchiveFiles int
	ArchiveIssue string
}

func (v ArchivedDayObservation) ArchiveReady() bool {
	return !v.Day.IsZero() && v.ArchiveID != "" && v.ArchiveFiles > 0 && v.ArchiveIssue == ""
}

func (v ArchivedDayObservation) ChangedSince(previous ArchivedDayObservation) bool {
	if !v.Available || !previous.Available {
		return false
	}
	return v.Epoch != previous.Epoch || v.Revision != previous.Revision ||
		previous.ArchiveReady() && (v.ArchiveReady() && v.ArchiveID != previous.ArchiveID || v.ArchiveIssue == "raw_archive_empty")
}

func (s *AIStrategy) ObserveArchivedDay(ctx context.Context, day time.Time) ArchivedDayObservation {
	if ctx == nil || day.IsZero() || workCheck(ctx) != nil {
		return ArchivedDayObservation{ArchiveIssue: "raw_archive_unavailable"}
	}
	observation := ArchivedDayObservation{Day: forecastDate(day), RawDayObservation: s.RawDayObservation(day)}
	if !observation.Available || !observation.Running || observation.Pending || observation.Issue != "" {
		return observation
	}
	if !relabelStableRawIdentity && workState(ctx) == nil {
		bounded, cancel, _, err := newWorkContext(ctx, s.cfg.CatchUpWork)
		if err != nil {
			observation.ArchiveIssue = "raw_archive_unavailable"
			return observation
		}
		defer cancel()
		ctx = bounded
	}
	root := filepath.Join(s.cfg.BaseDir(), "raw", forecastDate(day).Format("2006/01/02"))
	observation.ArchiveID, observation.ArchiveFiles, observation.ArchiveIssue = archivedDayIdentity(ctx, root)
	// Ignore today's writes. An append to the sampled date during the scan
	// prevents this observation from advancing the quiet period.
	after := s.RawDayObservation(day)
	if after != observation.RawDayObservation {
		return ArchivedDayObservation{Day: observation.Day, RawDayObservation: after, ArchiveIssue: "raw_archive_changing"}
	}
	return observation
}

type archivedDayFile struct {
	Name   string
	Stamp  relabelFileStamp
	SHA256 string
}

func archivedDayIdentity(ctx context.Context, root string) (string, int, string) {
	if err := historicalSafeRoot(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", 0, "raw_archive_empty"
		}
		return "", 0, "raw_archive_unavailable"
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", 0, "raw_archive_unavailable"
	}
	files := make([]archivedDayFile, 0, min(len(entries), dailyRawFileLimit))
	populated := false
	for _, entry := range entries {
		if err := workCheck(ctx); err != nil {
			return "", 0, "raw_archive_unavailable"
		}
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		if !trainingTicker(strings.TrimSuffix(name, ".txt")) || !entry.Type().IsRegular() || len(files) == dailyRawFileLimit {
			return "", 0, "raw_archive_invalid"
		}
		path := filepath.Join(root, name)
		row := archivedDayFile{Name: name}
		if relabelStableRawIdentity {
			info, err := relabelRawStamp(path)
			if err != nil || info.Inode == 0 {
				return "", 0, "raw_archive_unavailable"
			}
			row.Stamp = info
			populated = populated || info.Size > 0
		} else {
			// Where change times are unavailable, use the source bytes within
			// the configured observation budget.
			raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
			if err != nil {
				return "", 0, "raw_archive_unavailable"
			}
			row.SHA256 = trainingHash(raw)
			populated = populated || len(raw) > 0
		}
		files = append(files, row)
	}
	if !populated {
		return "", 0, "raw_archive_empty"
	}
	raw, err := json.Marshal(files)
	if err != nil || workCheck(ctx) != nil {
		return "", 0, "raw_archive_unavailable"
	}
	return trainingHash(raw), len(files), ""
}
