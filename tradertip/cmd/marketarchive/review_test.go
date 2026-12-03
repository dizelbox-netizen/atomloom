package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
)

func TestArchiveCLIReviewUsesExactAsOfAndNeverCapture(t *testing.T) {
	a := captured(t, `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01",1,10]]}}`)
	file := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(file, a.Artifact(), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	capture := func(context.Context, string, int) (*marketmeta.Archive, error) {
		calls++
		return nil, errors.New("private-token")
	}
	var out bytes.Buffer
	args := []string{"--inspect=" + file, "--expected-sha256=" + a.Info().ID, "--review-at=" + a.Info().CapturedAt.Format(time.RFC3339Nano)}
	if err := run(args, &out, capture); err != nil || calls != 0 {
		t.Fatal("offline review reached capture", err)
	}
	var report struct {
		ReadOnly bool
		Review   *marketmeta.ArchiveReview
	}
	if json.Unmarshal(out.Bytes(), &report) != nil || !report.ReadOnly || report.Review == nil || len(report.Review.Splits) != 1 || report.Review.Splits[0].After != 10 || !report.Review.AvailableAt.Equal(a.Info().CapturedAt) || report.Review.AdjustmentAuthorized || report.Review.LiveAuthorized {
		t.Fatal("review output changed field meaning", out.String())
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("review changed receipt")
	}
	out.Reset()
	args[2] = "--review-at=" + a.Info().CapturedAt.Add(-time.Nanosecond).Format(time.RFC3339Nano)
	if err := run(args, &out, capture); err == nil || out.Len() != 0 || calls != 0 || !strings.Contains(err.Error(), "archive_review_not_yet_available") {
		t.Fatal("historical review leaked future observations", out.String(), err)
	}
}

func TestArchiveCLIReviewRejectsInvalidClockAndCaptureCombinationBeforeEffects(t *testing.T) {
	calls := 0
	capture := func(context.Context, string, int) (*marketmeta.Archive, error) {
		calls++
		return nil, errors.New("unexpected")
	}
	for _, args := range [][]string{
		{"--inspect=not-read", "--expected-sha256=" + strings.Repeat("a", 64), "--review-at=private-token"},
		{"--inspect=not-read", "--expected-sha256=" + strings.Repeat("a", 64), "--review-at="},
		{"--inspect=not-read", "--expected-sha256=" + strings.Repeat("a", 64), "--review-at=0001-01-01T00:00:00Z"},
		{"--capture", "--source=splits", "--directory=not-created", "--review-at=2026-01-01T00:00:00Z"},
	} {
		var out bytes.Buffer
		err := run(args, &out, capture)
		if err == nil || out.Len() != 0 || calls != 0 || strings.Contains(err.Error(), "private-token") {
			t.Fatal("invalid review reached effect", out.String(), err)
		}
	}
}
