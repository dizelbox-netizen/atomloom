package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/durablefile"
)

const researchCheckpointMaxEvents = 100000
const researchCheckpointNodeBytes = 4096

type researchCheckpointHead struct {
	Version int    `json:"version"`
	Storage string `json:"storage"`
	Day     string `json:"day"`
	Attempt string `json:"attempt"`
	Start   string `json:"start"`
	Seed    string `json:"seed"`
	Count   int    `json:"count"`
	Reads   int    `json:"reads"`
	Last    string `json:"last,omitempty"`
	Receipt string `json:"receipt,omitempty"`
	Bundle  string `json:"bundle,omitempty"`
	Issue   string `json:"issue,omitempty"`
}
type researchCheckpointNode struct {
	Version  int                 `json:"version"`
	Start    string              `json:"start"`
	Sequence int                 `json:"sequence"`
	Parent   string              `json:"parent,omitempty"`
	Path     string              `json:"path"`
	Kind     string              `json:"kind"`
	Read     researchReadVersion `json:"read"`
}
type researchCheckpointWriter struct {
	cfg         Config
	day         time.Time
	head        researchCheckpointHead
	id          string
	broken      bool
	nodes       [][]byte
	nodeBytes   int
	bundleLimit int
}

func researchCheckpointRoot(cfg Config, day time.Time, attempt string) string {
	return filepath.Join(dailyJobRoot(cfg, day), "inputs", attempt)
}
func researchCheckpointNodePath(root string, n int) string {
	return filepath.Join(root, "events", fmt.Sprintf("%06d.json", n))
}
func validResearchVersion(v researchReadVersion) bool {
	if v.Reads < 1 || v.Reads > 1000000000 || v.Bytes < 0 || v.Bytes > trainingMaxBytes {
		return false
	}
	switch v.State {
	case "read":
		return trainingDigest(v.SHA256)
	case "absent", "canceled", "deadline", "budget_refused", "unavailable":
		return v.SHA256 == "" && v.Bytes == 0
	}
	return false
}
func (c *researchInputCapture) attachCheckpoint(ctx context.Context, day time.Time, start *dailyJobEvent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checkpoint != nil || c.issue != "" {
		return fmt.Errorf("input checkpoint cannot attach to incomplete/reused capture")
	}
	seed, err := saveResearchReceipt(c.cfg, c.snapshotLocked())
	if err != nil {
		return err
	}
	raw, err := json.Marshal(start)
	if err != nil {
		return err
	}
	w := &researchCheckpointWriter{cfg: c.cfg, day: day, head: researchCheckpointHead{Version: 1, Storage: rawStorageID(c.cfg), Day: forecastDate(day).Format("2006-01-02"), Attempt: start.Attempt, Start: trainingHash(raw), Seed: seed, Reads: c.reads}}
	w.bundleLimit = researchReceiptMaxBytes
	if work := workState(ctx); work != nil && work.limits.MaxPendingBytes/3 < int64(w.bundleLimit) {
		w.bundleLimit = int(work.limits.MaxPendingBytes / 3)
	}
	root := researchCheckpointRoot(c.cfg, day, start.Attempt)
	if err := dailySafeDirectory(root); err != nil {
		return err
	}
	if err := trainingMkdir(root); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(root, "current.json")); !os.IsNotExist(err) {
		return fmt.Errorf("input checkpoint already exists or unavailable")
	}
	if err := w.writeHead(); err != nil {
		return err
	}
	c.checkpoint = w
	return nil
}
func (w *researchCheckpointWriter) writeHead() error {
	raw, err := json.Marshal(w.head)
	if err != nil {
		return err
	}
	if err := checkpointMetadataWrite(filepath.Join(researchCheckpointRoot(w.cfg, w.day, w.head.Attempt), "current.json"), raw); err != nil {
		return err
	}
	w.id = trainingHash(raw)
	return nil
}

// Only already-owned, bounded bookkeeping is acknowledged here. A canceled
// read may record its failure, but this never reads more market/model data.
func checkpointMetadataWrite(path string, raw []byte) error {
	if len(raw) > researchCheckpointNodeBytes {
		return fmt.Errorf("input checkpoint metadata exceeds boundary")
	}
	if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}
func (w *researchCheckpointWriter) checkHead() error {
	if w.broken {
		return fmt.Errorf("input checkpoint acknowledgement is uncertain")
	}
	raw, err := trainingReadContext(context.Background(), filepath.Join(researchCheckpointRoot(w.cfg, w.day, w.head.Attempt), "current.json"), researchCheckpointNodeBytes)
	if err != nil || trainingHash(raw) != w.id {
		return fmt.Errorf("input checkpoint head changed")
	}
	return nil
}
func (c *researchInputCapture) checkpointReadLocked(path, kind string, v researchReadVersion) error {
	w := c.checkpoint
	if w == nil {
		return nil
	}
	fail := func(err error) error {
		w.broken = true
		c.issue = "checkpoint_failed"
		return fmt.Errorf("%w: input checkpoint unavailable: %v", ErrDailyResearchReview, err)
	}
	if err := w.checkHead(); err != nil {
		return fail(err)
	}
	if w.head.Receipt != "" || w.head.Count >= researchCheckpointMaxEvents {
		return fail(fmt.Errorf("input checkpoint closed or at capacity"))
	}
	node := researchCheckpointNode{Version: 1, Start: w.head.Start, Sequence: w.head.Count + 1, Parent: w.head.Last, Path: path, Kind: kind, Read: v}
	raw, err := json.Marshal(node)
	if err != nil {
		return fail(err)
	}
	dest := researchCheckpointNodePath(researchCheckpointRoot(w.cfg, w.day, w.head.Attempt), node.Sequence)
	if err := trainingMkdir(filepath.Dir(dest)); err != nil {
		return fail(err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fail(fmt.Errorf("input checkpoint event already exists or unavailable"))
	}
	if err := checkpointMetadataWrite(dest, raw); err != nil {
		return fail(err)
	}
	w.head.Count++
	w.head.Reads = c.reads
	w.head.Last = trainingHash(raw)
	if err := w.writeHead(); err != nil {
		return fail(err)
	}
	w.retainBundleNode(raw)
	return nil
}
func (c *researchInputCapture) sealCheckpoint(receipt string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.checkpoint
	if w == nil {
		return "", fmt.Errorf("input checkpoint absent")
	}
	if err := w.checkHead(); err != nil {
		return "", err
	}
	if !trainingDigest(receipt) || w.head.Reads != c.reads || w.head.Receipt != "" {
		return "", fmt.Errorf("input checkpoint final receipt mismatch")
	}
	w.head.Receipt, w.head.Issue = receipt, c.issue
	if err := w.prepareBundle(); err != nil {
		w.broken = true
		return "", err
	}
	if err := w.writeHead(); err != nil {
		w.broken = true
		return "", err
	}
	return w.id, nil
}
func researchCheckpointHeadContext(ctx context.Context, cfg Config, day time.Time, attempt, start string) (researchCheckpointHead, string, error) {
	var h researchCheckpointHead
	// The attempt is supplied by a previously validated daily journal, never a
	// user pathname. Still reject malformed direct calls before building a path.
	if !dailyAttemptIdentity(attempt) || !trainingDigest(start) {
		return h, "", fmt.Errorf("invalid input checkpoint identity")
	}
	raw, err := trainingReadContext(ctx, filepath.Join(researchCheckpointRoot(cfg, day, attempt), "current.json"), researchCheckpointNodeBytes)
	if err != nil {
		return h, "", err
	}
	if trainingJSON(raw, &h) != nil || h.Version != 1 && h.Version != 2 || h.Version == 1 && h.Bundle != "" || h.Version == 2 && (!trainingDigest(h.Bundle) || h.Receipt == "" || h.Count == 0) || h.Storage != rawStorageID(cfg) || h.Day != forecastDate(day).Format("2006-01-02") || h.Attempt != attempt || h.Start != start || !trainingDigest(h.Seed) || h.Count < 0 || h.Count > researchCheckpointMaxEvents || h.Reads < h.Count || h.Reads > 1000000000 || (h.Count == 0) != (h.Last == "") || h.Last != "" && !trainingDigest(h.Last) || h.Receipt != "" && !trainingDigest(h.Receipt) || h.Receipt == "" && h.Issue != "" || len(h.Issue) > 64 {
		return h, "", fmt.Errorf("invalid input checkpoint head")
	}
	return h, trainingHash(raw), nil
}
func readResearchCheckpointContext(ctx context.Context, cfg Config, day time.Time, attempt, start string) (researchInputReceipt, researchCheckpointHead, string, error) {
	return readResearchCheckpointPrefix(ctx, cfg, day, attempt, start, false)
}

// The recovery caller verifies the one extra event separately. Ordinary
// readers still require the event directory to match the acknowledged head.
func readResearchCheckpointPrefix(ctx context.Context, cfg Config, day time.Time, attempt, start string, extraEvent bool) (researchInputReceipt, researchCheckpointHead, string, error) {
	h, id, err := researchCheckpointHeadContext(ctx, cfg, day, attempt, start)
	if err != nil {
		return researchInputReceipt{}, h, id, err
	}
	eventCount := h.Count
	if extraEvent {
		if h.Version != 1 || h.Receipt != "" || h.Count >= researchCheckpointMaxEvents {
			return researchInputReceipt{}, h, id, fmt.Errorf("input checkpoint cannot have an unacknowledged event")
		}
		eventCount++
	}
	seed, err := readResearchReceipt(ctx, cfg, h.Seed)
	if err != nil || !seed.Complete {
		return seed, h, id, fmt.Errorf("input checkpoint seed unavailable")
	}
	root := researchCheckpointRoot(cfg, day, attempt)
	if err := dailySafeDirectory(filepath.Join(root, "events")); err != nil {
		return seed, h, id, err
	}
	dir, err := os.Open(filepath.Join(root, "events"))
	if os.IsNotExist(err) && eventCount == 0 {
		err = nil
	} else if err == nil {
		entries, e := dir.ReadDir(researchCheckpointMaxEvents + 1)
		dir.Close()
		if e != nil || len(entries) != eventCount {
			return seed, h, id, fmt.Errorf("input checkpoint event index/tail mismatch")
		}
		for _, entry := range entries {
			if err := workSpend(ctx, "", 0, 1); err != nil {
				return seed, h, id, err
			}
			var n int
			if _, e := fmt.Sscanf(entry.Name(), "%d.json", &n); e != nil || n < 1 || n > eventCount || entry.Name() != fmt.Sprintf("%06d.json", n) || !entry.Type().IsRegular() {
				return seed, h, id, fmt.Errorf("invalid input checkpoint event index")
			}
		}
	}
	if err != nil {
		return seed, h, id, err
	}
	if seed.Reads+h.Count != h.Reads {
		return seed, h, id, fmt.Errorf("input checkpoint read count mismatch")
	}
	packed, err := readResearchCheckpointBundleContext(ctx, cfg, h)
	if err != nil {
		return seed, h, id, err
	}
	last := ""
	index := map[string]int{}
	for i, e := range seed.Entries {
		index[e.Kind+":"+e.Path] = i
	}
	for n := 1; n <= h.Count; n++ {
		raw, err := researchCheckpointNodeContext(ctx, cfg, h, n, packed)
		if err != nil {
			return seed, h, id, err
		}
		var node researchCheckpointNode
		if trainingJSON(raw, &node) != nil || node.Version != 1 || node.Start != start || node.Sequence != n || node.Parent != last || node.Read.Reads != 1 || !validResearchVersion(node.Read) {
			return seed, h, id, fmt.Errorf("invalid input checkpoint event")
		}
		if err := mergeCheckpointRead(cfg, &seed, index, node); err != nil {
			return seed, h, id, err
		}
		last = trainingHash(raw)
	}
	if last != h.Last {
		return seed, h, id, fmt.Errorf("input checkpoint terminal hash mismatch")
	}
	if h.Receipt != "" {
		seed.Issue, seed.Complete = h.Issue, h.Issue == ""
		raw, err := json.Marshal(seed)
		if err != nil || trainingHash(raw) != h.Receipt {
			return seed, h, id, fmt.Errorf("input checkpoint final receipt hash mismatch")
		}
	}
	return seed, h, id, nil
}
func mergeCheckpointRead(cfg Config, v *researchInputReceipt, index map[string]int, node researchCheckpointNode) error {
	rel, ok := researchInputPath(cfg, filepath.Join(cfg.BaseDir(), filepath.FromSlash(node.Path)))
	if !ok || rel == "" || rel != node.Path || node.Kind != "file" && node.Kind != "directory" {
		return fmt.Errorf("input checkpoint path outside scope")
	}
	key := node.Kind + ":" + node.Path
	if i, found := index[key]; found {
		e := &v.Entries[i]
		last := &e.Versions[len(e.Versions)-1]
		if last.State == node.Read.State && last.SHA256 == node.Read.SHA256 && last.Bytes == node.Read.Bytes {
			last.Reads++
		} else {
			if len(e.Versions) >= 1024 {
				return fmt.Errorf("input checkpoint version capacity")
			}
			e.Versions = append(e.Versions, node.Read)
		}
	} else {
		if len(v.Entries) >= researchReceiptMaxEntries {
			return fmt.Errorf("input checkpoint entry capacity")
		}
		index[key] = len(v.Entries)
		v.Entries = append(v.Entries, researchInputEntry{Path: node.Path, Kind: node.Kind, Versions: []researchReadVersion{node.Read}})
	}
	v.Reads++
	return nil
}
func dailyEventID(event *dailyJobEvent) string {
	raw, _ := json.Marshal(event)
	return trainingHash(raw)
}

func dailyAttemptIdentity(s string) bool {
	v, err := uuid.Parse(s)
	return err == nil && v.String() == s
}
