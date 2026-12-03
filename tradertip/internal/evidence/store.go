// Package evidence preserves immutable raw broker observations. It has no
// trading authority, accounting replay, normalization or hold-release API.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/broker"
)

type DocumentRef struct {
	Kind        string          `json:"kind"`
	RequestedAt time.Time       `json:"requestedAt"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	Request     json.RawMessage `json:"request"`
	SHA256      string          `json:"sha256"`
	Bytes       int             `json:"bytes"`
}

type Manifest struct {
	Capture       broker.AccountEvidence `json:"capture"`
	Documents     []DocumentRef          `json:"documents"`
	MayClearHolds bool                   `json:"mayClearHolds"`
}

func digest(raw []byte) string { s := sha256.Sum256(raw); return hex.EncodeToString(s[:]) }

func directory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	s, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("evidence directory must not be a symlink")
	}
	return nil
}

func exclusive(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, writeErr := f.Write(raw)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil || n != len(raw) {
		return fmt.Errorf("incomplete evidence write; retained for inspection")
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Store deduplicates response bytes only. Separate manifests preserve every
// observation time, requested range and partial failure; prior data is not edited.
func Store(root string, capture broker.AccountEvidence) (string, error) {
	if capture.Version != 1 || capture.StartedAt.IsZero() || capture.FinishedAt.Before(capture.StartedAt) || len(capture.Documents) > 24 || (capture.Complete && capture.Failure != "") {
		return "", fmt.Errorf("invalid capture manifest")
	}
	for _, p := range []string{root, filepath.Join(root, "objects"), filepath.Join(root, "captures")} {
		if err := directory(p); err != nil {
			return "", err
		}
	}
	m := Manifest{Capture: capture, Documents: []DocumentRef{}}
	m.Capture.Documents = nil
	total := 0
	for _, doc := range capture.Documents {
		total += len(doc.Response)
		if doc.Kind == "" || doc.RequestedAt.IsZero() || doc.ReceivedAt.Before(doc.RequestedAt) || !json.Valid(doc.Request) || !json.Valid(doc.Response) || len(doc.Response) > 8<<20 || total > 64<<20 {
			return "", fmt.Errorf("invalid evidence document")
		}
		hash := digest(doc.Response)
		name := filepath.Join(root, "objects", hash+".json")
		if err := exclusive(name, doc.Response); err != nil {
			if !os.IsExist(err) {
				return "", err
			}
			stat, err := os.Lstat(name)
			if err != nil || !stat.Mode().IsRegular() || stat.Size() != int64(len(doc.Response)) {
				return "", fmt.Errorf("existing evidence object is invalid")
			}
			previous, err := os.ReadFile(name)
			if err != nil || digest(previous) != hash {
				return "", fmt.Errorf("existing evidence object changed")
			}
		}
		m.Documents = append(m.Documents, DocumentRef{Kind: doc.Kind, RequestedAt: doc.RequestedAt, ReceivedAt: doc.ReceivedAt, Request: doc.Request, SHA256: hash, Bytes: len(doc.Response)})
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	name := filepath.Join(root, "captures", capture.StartedAt.UTC().Format("20060102T150405.000000000Z")+"-"+uuid.NewString()+".json")
	if err := exclusive(name, append(raw, '\n')); err != nil {
		return "", err
	}
	return name, nil
}
