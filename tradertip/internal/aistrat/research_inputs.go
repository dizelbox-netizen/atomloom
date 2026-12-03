package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tradertip/internal/durablefile"
)

const researchReceiptSchema = "aistrat-read-inputs-v1"
const researchReceiptMaxBytes = 8 << 20
const researchReceiptMaxEntries = 100000

type researchReadVersion struct {
	State  string `json:"state"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int    `json:"bytes"`
	Reads  int    `json:"reads"`
}
type researchInputEntry struct {
	Path     string                `json:"path"`
	Kind     string                `json:"kind"`
	Versions []researchReadVersion `json:"versions"`
}
type researchInputReceipt struct {
	Schema   string               `json:"schema"`
	Scope    string               `json:"scope"`
	Complete bool                 `json:"complete"`
	Issue    string               `json:"issue,omitempty"`
	Reads    int                  `json:"reads"`
	Entries  []researchInputEntry `json:"entries"`
}
type researchCaptureKey struct{}
type researchInputCapture struct {
	declaredRoot, declaredAlias string
	checkpoint                  *researchCheckpointWriter
	mu                          sync.Mutex
	cfg                         Config
	entries                     []researchInputEntry
	index                       map[string]int
	objects                     map[string]bool
	verified                    map[string]bool
	reads, metadataBytes        int
	issue                       string
}

func newResearchCapture(cfg Config) *researchInputCapture {
	return &researchInputCapture{cfg: cfg, index: map[string]int{}, objects: map[string]bool{}, verified: map[string]bool{}, entries: []researchInputEntry{}}
}
func researchCapture(ctx context.Context) *researchInputCapture {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(researchCaptureKey{}).(*researchInputCapture)
	return v
}
func withResearchCapture(ctx context.Context, c *researchInputCapture) context.Context {
	return context.WithValue(ctx, researchCaptureKey{}, c)
}
func researchInputRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "research-inputs") }
func researchInputObject(cfg Config, id string) string {
	return filepath.Join(researchInputRoot(cfg), "objects", id[:2], id)
}

func researchInputPath(cfg Config, path string) (string, bool) {
	root, err := filepath.Abs(cfg.BaseDir())
	if err != nil {
		return "", false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "\\") || len(rel) > 512 {
		return "", false
	}
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		covered := part == ".covered" && parts[0] == "labeled" && i == len(parts)-1 && trainingKey(strings.Join(parts[1:], "/"))
		if part == "" || strings.HasPrefix(part, ".") && !covered {
			return "", false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
				return "", false
			}
		}
	}
	switch parts[0] {
	case "declared-raw":
		if len(parts) < 2 || !trainingDigest(parts[1]) {
			return "", false
		}
		return rel, true
	case "raw", "labeled", "models", "training-store", "forecast-store", "catchup-work", "raw-recovery":
		return rel, true
	case "research-jobs", "research-inputs", "model-candidates", "model-admissions":
		return "", true // Evidence must not recursively become its own input.
	default:
		return "", false
	}
}

func putResearchInput(ctx context.Context, cfg Config, raw []byte) (string, error) {
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if len(raw) > trainingMaxBytes {
		return "", fmt.Errorf("research input object exceeds boundary")
	}
	id := trainingHash(raw)
	path := researchInputObject(cfg, id)
	if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
		return "", err
	}
	prior, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if err == nil {
		if trainingHash(prior) != id {
			return "", fmt.Errorf("%w: research input object corrupted", ErrDailyResearchReview)
		}
		return id, workCheck(ctx)
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err := trainingMkdir(filepath.Dir(path)); err != nil {
		return "", err
	}
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		return "", err
	}
	return id, workCheck(ctx)
}

// Successful bytes are archived before the caller may consume them. Refused or
// canceled reads record no invented data. Errors are classified without copying
// potentially sensitive OS/API error strings into research evidence.
func observeResearchRead(ctx context.Context, path, kind string, raw []byte, cause error) error {
	c := researchCapture(ctx)
	if c == nil {
		return nil
	}
	rel, allowed := researchInputPath(c.cfg, path)
	if allowed && rel == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.declaredRoot != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			if suffix, within := pathWithin(c.declaredRoot, absolute); within {
				alias := c.declaredAlias
				if suffix != "." {
					alias += "/" + filepath.ToSlash(suffix)
				}
				rel, allowed = researchInputPath(c.cfg, filepath.Join(c.cfg.BaseDir(), filepath.FromSlash(alias)))
			}
		}
	}
	if c.issue != "" {
		return fmt.Errorf("research input capture incomplete: %s", c.issue)
	}
	if !allowed {
		c.issue = "unscoped_input"
		return fmt.Errorf("research input outside declared data scope")
	}
	v := researchReadVersion{State: "read", Bytes: len(raw), Reads: 1}
	if cause != nil {
		v.Bytes = 0
		switch {
		case os.IsNotExist(cause):
			v.State = "absent"
		case errors.Is(cause, context.Canceled):
			v.State = "canceled"
		case errors.Is(cause, context.DeadlineExceeded):
			v.State = "deadline"
		case errors.Is(cause, ErrWorkBudget):
			v.State = "budget_refused"
		default:
			v.State = "unavailable"
		}
	} else {
		id := trainingHash(raw)
		if !c.objects[id] {
			var err error
			id, err = putResearchInput(ctx, c.cfg, raw)
			if err != nil {
				c.issue = "object_capture_failed"
				return fmt.Errorf("research input copy unavailable: %w", err)
			}
			c.objects[id] = true
		}
		v.SHA256 = id
	}
	key := kind + ":" + rel
	at, found := c.index[key]
	if !found {
		if len(c.entries) >= researchReceiptMaxEntries {
			c.issue = "entry_capacity"
			return ErrWorkBudget
		}
		if len(rel)+len(kind)+384 > researchReceiptMaxBytes-c.metadataBytes {
			c.issue = "metadata_capacity"
			return ErrWorkBudget
		}
		at = len(c.entries)
		c.index[key] = at
		c.entries = append(c.entries, researchInputEntry{Path: rel, Kind: kind, Versions: []researchReadVersion{}})
		c.metadataBytes += len(rel) + len(kind) + 128
	}
	versions := c.entries[at].Versions
	if len(versions) > 0 {
		last := &versions[len(versions)-1]
		if last.State == v.State && last.SHA256 == v.SHA256 && last.Bytes == v.Bytes {
			last.Reads++
			c.reads++
			return c.checkpointReadLocked(rel, kind, v)
		}
	}
	if len(versions) >= 1024 || c.metadataBytes > researchReceiptMaxBytes-256 {
		c.issue = "metadata_capacity"
		return ErrWorkBudget
	}
	c.entries[at].Versions = append(versions, v)
	c.metadataBytes += 256
	c.reads++
	return c.checkpointReadLocked(rel, kind, v)
}

func (c *researchInputCapture) snapshot() researchInputReceipt {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *researchInputCapture) snapshotLocked() researchInputReceipt {
	v := researchInputReceipt{Schema: researchReceiptSchema, Scope: "aistrat_context_file_and_directory_reads", Complete: c.issue == "", Issue: c.issue, Reads: c.reads, Entries: make([]researchInputEntry, len(c.entries))}
	for i, e := range c.entries {
		v.Entries[i] = e
		v.Entries[i].Versions = append([]researchReadVersion(nil), e.Versions...)
	}
	return v
}
func saveResearchReceipt(cfg Config, v researchInputReceipt) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > researchReceiptMaxBytes {
		return "", fmt.Errorf("research receipt exceeds metadata boundary")
	}
	// This writes only already-owned metadata after cancellation, not more data IO.
	id, err := putResearchInput(context.Background(), cfg, raw)
	if err != nil {
		return "", err
	}
	_, err = readResearchReceipt(context.Background(), cfg, id)
	return id, err
}
func readResearchReceipt(ctx context.Context, cfg Config, id string) (researchInputReceipt, error) {
	var v researchInputReceipt
	if !trainingDigest(id) {
		return v, fmt.Errorf("invalid research receipt identity")
	}
	raw, err := trainingReadContext(ctx, researchInputObject(cfg, id), researchReceiptMaxBytes)
	if err != nil || trainingHash(raw) != id || trainingJSON(raw, &v) != nil || v.Schema != researchReceiptSchema || v.Scope != "aistrat_context_file_and_directory_reads" || v.Reads < 0 || v.Reads > 1000000000 || v.Entries == nil || len(v.Entries) > researchReceiptMaxEntries || v.Complete != (v.Issue == "") {
		return v, fmt.Errorf("research receipt unavailable or invalid")
	}
	seen := map[string]bool{}
	reads := 0
	for _, e := range v.Entries {
		rel, ok := researchInputPath(cfg, filepath.Join(cfg.BaseDir(), filepath.FromSlash(e.Path)))
		if !ok || rel != e.Path || e.Path == "" || e.Kind != "file" && e.Kind != "directory" || len(e.Versions) == 0 || len(e.Versions) > 1024 || seen[e.Kind+":"+e.Path] {
			return v, fmt.Errorf("invalid research input entry")
		}
		seen[e.Kind+":"+e.Path] = true
		for _, version := range e.Versions {
			if !validResearchVersion(version) || version.Reads > v.Reads-reads {
				return v, fmt.Errorf("invalid research input counters")
			}
			reads += version.Reads
			switch version.State {
			case "read":
				if !trainingDigest(version.SHA256) {
					return v, fmt.Errorf("invalid input object reference")
				}
			case "absent", "canceled", "deadline", "budget_refused", "unavailable":
				if version.SHA256 != "" || version.Bytes != 0 {
					return v, fmt.Errorf("failed input invents bytes")
				}
			default:
				return v, fmt.Errorf("unknown input read state")
			}
		}
	}
	if reads != v.Reads {
		return v, fmt.Errorf("research input read count mismatch")
	}
	return v, nil
}
func verifyResearchReceipt(ctx context.Context, cfg Config, id string) error {
	// Reuse checks only inside this one owned workflow/lease, never as a
	// process-persistent same-size cache over mutable source files.
	if c := researchCapture(ctx); c != nil {
		c.mu.Lock()
		verified := c.verified[id]
		c.mu.Unlock()
		if verified {
			return nil
		}
	}
	v, err := readResearchReceipt(ctx, cfg, id)
	if err != nil {
		return err
	}
	if !v.Complete {
		return fmt.Errorf("research receipt incomplete")
	}
	if err := verifyResearchCopiesContext(ctx, cfg, v); err != nil {
		return err
	}
	if c := researchCapture(ctx); c != nil {
		c.mu.Lock()
		c.verified[id] = true
		c.mu.Unlock()
	}
	return nil
}

// Even an incomplete attempt may contain acknowledged successful reads. Their
// exact archived prefix must remain verifiable before another worker proceeds.
func verifyResearchCopiesContext(ctx context.Context, cfg Config, v researchInputReceipt) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	seen := map[string]int{}
	for _, e := range v.Entries {
		for _, version := range e.Versions {
			if version.State != "read" {
				continue
			}
			if !trainingDigest(version.SHA256) || version.Bytes < 0 || version.Bytes > trainingMaxBytes {
				return fmt.Errorf("invalid research input content declaration")
			}
			if size, found := seen[version.SHA256]; found {
				if size != version.Bytes {
					return fmt.Errorf("research input byte declarations conflict")
				}
				continue
			}
			seen[version.SHA256] = version.Bytes
			path := researchInputObject(cfg, version.SHA256)
			raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
			if err != nil || len(raw) != version.Bytes || trainingHash(raw) != version.SHA256 {
				return fmt.Errorf("research input content unavailable or changed")
			}
			if c := researchCapture(ctx); c != nil {
				c.mu.Lock()
				c.objects[version.SHA256] = true
				c.mu.Unlock()
			}
		}
	}
	return verifyDeclaredResearchBindings(ctx, cfg, v)
}

// A sealed checkpoint reconstructs the exact receipt, not an approximation of
// its paths or sizes. Validate both documents before checking their shared
// objects once. Independent calls to verifyResearchCopiesContext still read
// the bytes again: writable filesystem objects are never trusted by mtime,
// pathname, size or an earlier object's verification flag.
func verifyResearchCheckpointInputsContext(ctx context.Context, cfg Config, prefix researchInputReceipt, receipt string) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	if receipt != "" {
		raw, err := json.Marshal(prefix)
		if err != nil || !trainingDigest(receipt) || trainingHash(raw) != receipt {
			return fmt.Errorf("input checkpoint receipt binding changed")
		}
		if _, err := readResearchReceipt(ctx, cfg, receipt); err != nil {
			return err
		}
	}
	if err := verifyResearchCopiesContext(ctx, cfg, prefix); err != nil {
		return err
	}
	if receipt != "" && prefix.Complete {
		if c := researchCapture(ctx); c != nil {
			c.mu.Lock()
			c.verified[receipt] = true
			c.mu.Unlock()
		}
	}
	return workCheck(ctx)
}
