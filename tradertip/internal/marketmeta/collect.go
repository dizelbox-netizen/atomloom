package marketmeta

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// FetchCurrent performs one bounded public reference request, with no broker,
// key loading, retry loop or background scheduling. Tests inject a local doer.
func FetchCurrent(ctx context.Context, client HTTPDoer, ticker string, clock func() time.Time) (*Snapshot, error) {
	endpoint, err := ReferenceURL(ticker)
	if err != nil {
		return nil, err
	}
	if clock == nil {
		clock = time.Now
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	started := clock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("public reference request unavailable")
	}
	if response == nil || response.Body == nil {
		return nil, fmt.Errorf("public reference response unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("public reference HTTP status %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, MaxSourceBytes+1))
	if err != nil || len(raw) > MaxSourceBytes {
		return nil, fmt.Errorf("public reference response exceeds budget or is incomplete")
	}
	return Current(raw, ticker, started, clock())
}

// Save writes a new immutable artifact. Existing identical bytes are accepted;
// other content, symbolic destinations and partial writes never get replaced.
func Save(directory string, s *Snapshot) (string, error) {
	if s == nil || s.info.ID == "" {
		return "", fmt.Errorf("metadata snapshot unavailable")
	}
	return saveArtifact(directory, s.info.ID, s.Artifact())
}

// saveArtifact is shared by reference snapshots and raw archive receipts.
// Identity belongs to the exact artifact bytes, never a mutable filename.
func saveArtifact(directory, id string, raw []byte) (string, error) {
	if id == "" || digest(raw) != id {
		return "", fmt.Errorf("metadata artifact identity differs")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(directory, id+".json")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		st, statErr := os.Lstat(path)
		if statErr != nil || !st.Mode().IsRegular() || st.Size() != int64(len(raw)) {
			return "", fmt.Errorf("metadata destination conflicts")
		}
		existingFile, openErr := os.Open(path)
		if openErr != nil {
			return "", fmt.Errorf("metadata destination unavailable")
		}
		defer existingFile.Close()
		opened, statErr := existingFile.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(st, opened) {
			return "", fmt.Errorf("metadata destination changed")
		}
		existing, readErr := io.ReadAll(io.LimitReader(existingFile, int64(len(raw))+1))
		after, statErr := existingFile.Stat()
		if readErr != nil || statErr != nil || !after.ModTime().Equal(opened.ModTime()) || after.Size() != opened.Size() || !bytes.Equal(existing, raw) {
			return "", fmt.Errorf("metadata destination conflicts")
		}
		return path, nil
	}
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		f.Close()
		if !complete {
			os.Remove(path)
		}
	}()
	if n, err := f.Write(raw); err != nil || n != len(raw) {
		return "", fmt.Errorf("metadata write incomplete")
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return "", err
	}
	complete = true
	return path, nil
}

func SaveArchive(directory string, a *Archive) (string, error) {
	if a == nil || a.info.ID == "" {
		return "", fmt.Errorf("archive observation unavailable")
	}
	return saveArtifact(directory, a.info.ID, a.Artifact())
}

// FetchArchive captures one public response, without credentials, proxies,
// redirects or retries. The injected doer is a trusted test boundary.
// Bounded rejected or partial response bodies remain inspectable evidence.
func FetchArchive(ctx context.Context, client HTTPDoer, kind string, start int, clock func() time.Time) (*Archive, error) {
	endpoint, err := ArchiveURL(kind, start)
	if err != nil || ctx == nil {
		return nil, fmt.Errorf("archive source or context invalid")
	}
	if clock == nil {
		clock = time.Now
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSHandshakeTimeout: 10 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	started := clock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("archive request invalid")
	}
	response, err := client.Do(req)
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err != nil || response == nil || response.Body == nil {
		return nil, fmt.Errorf("public archive response unavailable")
	}
	source, readErr := io.ReadAll(io.LimitReader(response.Body, MaxArchiveSourceBytes+1))
	issue := ""
	if readErr != nil {
		issue = "archive_body_incomplete"
	}
	if len(source) > MaxArchiveSourceBytes {
		source, issue = source[:MaxArchiveSourceBytes], "archive_body_truncated"
	}
	return newArchive(kind, start, response.StatusCode, source, started, clock(), issue)
}
