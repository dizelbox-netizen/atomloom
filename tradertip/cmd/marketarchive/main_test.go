package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
)

type doer func(*http.Request) (*http.Response, error)

func (d doer) Do(r *http.Request) (*http.Response, error) { return d(r) }

func captured(t *testing.T, body string) *marketmeta.Archive {
	t.Helper()
	a, err := marketmeta.FetchArchive(context.Background(), doer(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}), marketmeta.ArchiveSplits, 0, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestArchiveCLIRejectsAmbiguousBrokerAndSecretOptionsBeforeCapture(t *testing.T) {
	calls := 0
	capture := func(context.Context, string, int) (*marketmeta.Archive, error) {
		calls++
		return nil, errors.New("unexpected")
	}
	cases := [][]string{
		nil, {"--capture"}, {"--capture", "--source=splits"}, {"--capture", "--source=prices", "--directory=unused"},
		{"--capture", "--source=splits", "--start=1", "--directory=unused"}, {"--capture", "--source=listing", "--start=-1", "--directory=unused"},
		{"--capture", "--source=splits", "--directory=unused", "--inspect=unused"},
		{"--token=private-token"}, {"--account=private-account"}, {"--live"}, {"--paper"}, {"--endpoint=https://private-token"},
		{"--inspect=unused"}, {"--inspect=unused", "--expected-sha256=private-token"},
		{"--inspect=unused", "--expected-sha256=" + strings.Repeat("a", 64), "--start=0"},
		{"--capture", "--source=splits", "--directory=unused", "private-token"},
	}
	for _, args := range cases {
		var out bytes.Buffer
		err := run(args, &out, capture)
		if err == nil || calls != 0 || out.Len() != 0 || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid options reached effects or exposed values", err)
		}
	}
}

func TestArchiveCLICapturesThenInspectsExactReceiptWithoutNetwork(t *testing.T) {
	a := captured(t, `{"splits":{"columns":["SECID"],"data":[["A"]]}}`)
	calls := 0
	dir := t.TempDir()
	var out bytes.Buffer
	err := run([]string{"--capture", "--source=splits", "--directory=" + dir}, &out, func(ctx context.Context, kind string, start int) (*marketmeta.Archive, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || kind != marketmeta.ArchiveSplits || start != 0 {
			t.Fatal("capture contract")
		}
		return a, nil
	})
	if err != nil || calls != 1 {
		t.Fatal("capture", err)
	}
	var result struct {
		Status, Path string
		ReadOnly     bool
		marketmeta.ArchiveInfo
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "CAPTURED_RAW_ARCHIVE_ONLY" || result.ReadOnly || result.LiveAuthorized || result.Rows != 1 {
		t.Fatal("capture result", out.String())
	}
	before, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	err = run([]string{"--inspect=" + result.Path, "--expected-sha256=" + a.Info().ID}, &out, nil)
	if err != nil || !strings.Contains(out.String(), `"readOnly":true`) {
		t.Fatal("inspection", err)
	}
	after, err := os.ReadFile(result.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inspection changed evidence")
	}
	if err := run([]string{"--inspect=" + result.Path, "--expected-sha256=" + strings.Repeat("0", 64)}, io.Discard, nil); err == nil {
		t.Fatal("wrong identity admitted")
	}
	linked := filepath.Join(dir, "linked.json")
	if err := os.Symlink(result.Path, linked); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"--inspect=" + linked, "--expected-sha256=" + a.Info().ID}, io.Discard, nil); err == nil {
		t.Fatal("linked inspection admitted")
	}
}

func TestArchiveCLIRejectedSourceIsSavedBeforeError(t *testing.T) {
	a := captured(t, `{"splits":{"columns":["SECID"],"data":[[1,2]]}}`)
	dir := t.TempDir()
	var out bytes.Buffer
	err := run([]string{"--capture", "--source=splits", "--directory=" + dir}, &out, func(context.Context, string, int) (*marketmeta.Archive, error) { return a, nil })
	if err == nil || !strings.Contains(err.Error(), "archive_source_row_width_invalid") {
		t.Fatal("source rejection lost", err)
	}
	raw, readErr := os.ReadFile(filepath.Join(dir, a.Info().ID+".json"))
	if readErr != nil || !bytes.Equal(raw, a.Artifact()) || out.Len() == 0 {
		t.Fatal("failed source evidence lost", readErr)
	}
}

func TestArchiveCLITransportErrorsAreRedacted(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"--capture", "--source=splits", "--directory=" + t.TempDir()}, &out, func(context.Context, string, int) (*marketmeta.Archive, error) {
		return nil, errors.New("private-token")
	})
	if err == nil || strings.Contains(err.Error(), "private-token") || out.Len() != 0 {
		t.Fatal("transport error leaked", err)
	}
}
