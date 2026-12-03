package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/durablefile"
)

var ErrDailyResearchReview = errors.New("daily research requires explicit review")

const dailyJobMaxEvents = 2048
const dailyJobMaxBytes = 2 << 20

type dailyJobHead struct {
	Version int    `json:"version"`
	Storage string `json:"storage"`
	Day     string `json:"day"`
	Count   int    `json:"count"`
	Last    string `json:"last"`
}

type dailyJobEvent struct {
	Version  int            `json:"version"`
	Parent   string         `json:"parent"`
	Sequence int            `json:"sequence"`
	Day      string         `json:"day"`
	At       time.Time      `json:"at"`
	Kind     string         `json:"kind"`
	Attempt  string         `json:"attempt"`
	Start    *dailyJobStart `json:"start,omitempty"`
	End      *dailyJobEnd   `json:"end,omitempty"`
	Issue    string         `json:"issue,omitempty"`
}

type dailyJobView struct {
	head  dailyJobHead
	last  *dailyJobEvent
	start *dailyJobEvent
}

func dailyJobRoot(cfg Config, day time.Time) string {
	return filepath.Join(cfg.BaseDir(), "research-jobs", forecastDate(day).Format("2006/01/02"))
}
func dailyJobObject(root, id string) string { return filepath.Join(root, "objects", id[:2], id) }

func dailyJobIndex(root string, sequence int) string {
	return filepath.Join(root, "events", fmt.Sprintf("%06d", sequence))
}

func dailySafeDirectory(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		st, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return fmt.Errorf("daily directory is nonregular or linked")
		}
		if filepath.Dir(path) == path {
			return nil
		}
		path = filepath.Dir(path)
	}
}

func validateDailyIndices(ctx context.Context, root string, count int) error {
	if count == 0 {
		if _, err := os.Lstat(filepath.Join(root, "objects")); !os.IsNotExist(err) {
			return fmt.Errorf("empty daily head has unexplained objects")
		}
	}
	if err := dailySafeDirectory(filepath.Join(root, "events")); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Join(root, "events"))
	if os.IsNotExist(err) && count == 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("daily event index unavailable")
	}
	defer dir.Close()
	entries, err := dir.ReadDir(dailyJobMaxEvents + 1)
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) != count {
		return fmt.Errorf("daily head/index mismatch; explicit review required")
	}
	for _, entry := range entries {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		var n int
		if _, err := fmt.Sscanf(entry.Name(), "%d", &n); err != nil || n < 1 || n > count || entry.Name() != fmt.Sprintf("%06d", n) || !entry.Type().IsRegular() {
			return fmt.Errorf("invalid daily event index")
		}
	}
	return nil
}

func readDailyJobObject(ctx context.Context, root, id string) (*dailyJobEvent, error) {
	if !trainingDigest(id) {
		return nil, fmt.Errorf("invalid daily event identity")
	}
	raw, err := trainingReadContext(ctx, dailyJobObject(root, id), dailyJobMaxBytes)
	if err != nil || trainingHash(raw) != id {
		return nil, fmt.Errorf("daily event unavailable or changed")
	}
	var event dailyJobEvent
	if trainingJSON(raw, &event) != nil || event.Version != 1 || event.Sequence < 1 || event.Sequence > dailyJobMaxEvents || event.At.IsZero() || event.Day == "" || event.Attempt == "" || event.Parent != "" && !trainingDigest(event.Parent) {
		return nil, fmt.Errorf("invalid daily event")
	}
	parsed, parseErr := uuid.Parse(event.Attempt)
	if parseErr != nil || parsed.String() != event.Attempt {
		return nil, fmt.Errorf("invalid daily attempt identity")
	}
	switch event.Kind {
	case "start":
		if event.Start == nil || event.Start.Source.Day != event.Day || event.End != nil || event.Issue != "" || validateDailyStart(event.Start) != nil {
			return nil, fmt.Errorf("invalid daily start")
		}
	case "terminal":
		if event.End == nil || event.Start != nil || event.Issue != "" || validateDailyEnd(event.End) != nil {
			return nil, fmt.Errorf("invalid daily terminal")
		}
	case "review":
		if event.Start != nil || event.End != nil || event.Issue != "unfinished_attempt" && event.Issue != "source_changed" && event.Issue != "configuration_or_artifact_changed" && event.Issue != "model_reference_changed" && event.Issue != "input_evidence_unavailable" {
			return nil, fmt.Errorf("invalid daily review")
		}
	default:
		return nil, fmt.Errorf("unknown daily event")
	}
	return &event, nil
}

// Full validation before mutation; the read-only status uses bounded latest
// metadata and explicitly does not claim full-chain verification or liveness.
func readDailyJob(ctx context.Context, cfg Config, day time.Time, full bool) (*dailyJobView, error) {
	root := dailyJobRoot(cfg, day)
	if err := dailySafeDirectory(root); err != nil {
		return nil, err
	}
	marker, me := trainingReadContext(ctx, filepath.Join(root, "activated.json"), 256)
	raw, he := trainingReadContext(ctx, filepath.Join(root, "current.json"), 4096)
	if os.IsNotExist(me) && os.IsNotExist(he) {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, e := range entries {
			if e.Name() != "writer.lock" {
				return nil, fmt.Errorf("unactivated daily store has unexplained files")
			}
		}
		return nil, nil
	}
	if me != nil || he != nil || string(marker) != `{"version":1}` {
		return nil, fmt.Errorf("activated daily store unavailable; fresh fallback forbidden")
	}
	var head dailyJobHead
	if trainingJSON(raw, &head) != nil || head.Version != 1 || head.Day != forecastDate(day).Format("2006-01-02") || head.Storage != rawStorageID(cfg) || head.Count < 0 || head.Count > dailyJobMaxEvents || (head.Count == 0) != (head.Last == "") || head.Last != "" && !trainingDigest(head.Last) {
		return nil, fmt.Errorf("invalid/foreign daily head")
	}
	view := &dailyJobView{head: head}
	if full {
		if err := validateDailyIndices(ctx, root, head.Count); err != nil {
			return nil, err
		}
	}
	id := head.Last
	var next *dailyJobEvent
	for seq := head.Count; seq > 0; seq-- {
		if !full && head.Count-seq >= 3 {
			return nil, fmt.Errorf("daily status metadata depth exceeded")
		}
		event, err := readDailyJobObject(ctx, root, id)
		if err != nil {
			return nil, err
		}
		index, err := trainingReadContext(ctx, dailyJobIndex(root, seq), 128)
		if err != nil || string(index) != id+"\n" {
			return nil, fmt.Errorf("daily event index binding mismatch")
		}
		if event.Sequence != seq || event.Day != head.Day || seq == 1 && event.Parent != "" || seq > 1 && event.Parent == "" {
			return nil, fmt.Errorf("daily chain boundary mismatch")
		}
		if seq == 1 && event.Start != nil && event.Start.ReviewID != "" {
			return nil, fmt.Errorf("first research start cannot reference a prior review")
		}
		if view.last == nil {
			view.last = event
		}
		if next != nil {
			if next.At.Before(event.At) {
				return nil, fmt.Errorf("daily journal clock moved backwards")
			}
			if next.Kind == "terminal" && event.Start != nil {
				if (event.Start.InputCheckpointVersion == 1) != (next.End.InputCheckpointSHA256 != "") {
					return nil, fmt.Errorf("terminal input checkpoint differs from start")
				}
				expected := ""
				if workerResearchMode(event.Start.Mode) {
					expected = event.Start.Mode
				}
				if next.End.WorkerMode != expected {
					return nil, fmt.Errorf("terminal worker scope differs from start")
				}
			}
			if next.Kind == "terminal" && (event.Kind != "start" || event.Attempt != next.Attempt) {
				return nil, fmt.Errorf("daily terminal lacks matching start")
			}
			if next.Kind == "start" {
				if ref := next.Start.ReviewID; ref != "" {
					d, err := committedResearchReview(ctx, cfg, event.Day, event.Attempt, id, ref, event.Sequence)
					if err != nil || d.At.After(next.At) {
						return nil, errors.Join(err, fmt.Errorf("daily start crosses boundary without its exact committed review"))
					}
				} else if event.Kind != "terminal" || event.End.Status == "review_required" {
					return nil, fmt.Errorf("daily start crosses unresolved event")
				}
			}
			if next.Kind == "review" && event.Attempt != next.Attempt {
				return nil, fmt.Errorf("daily review attempt mismatch")
			}
		}
		if view.start == nil && event.Kind == "start" {
			view.start = event
		}
		if !full && (view.last.Kind == "start" || view.start != nil) {
			break
		}
		next, id = event, event.Parent
	}
	if head.Count > 0 && view.start == nil {
		return nil, fmt.Errorf("daily start unavailable")
	}
	return view, nil
}

func appendDailyJob(cfg Config, day time.Time, view *dailyJobView, event dailyJobEvent) (*dailyJobView, error) {
	root := dailyJobRoot(cfg, day)
	if view == nil {
		view = &dailyJobView{head: dailyJobHead{Version: 1, Day: forecastDate(day).Format("2006-01-02"), Storage: rawStorageID(cfg)}}
		if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(view.head)
		if err := durablefile.Write(filepath.Join(root, "current.json"), raw, 0600); err != nil {
			return nil, err
		}
	}
	if view.head.Count >= dailyJobMaxEvents {
		return nil, fmt.Errorf("daily event capacity reached")
	}
	event.Version, event.Parent, event.Sequence, event.Day = 1, view.head.Last, view.head.Count+1, view.head.Day
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	if view.last != nil && event.At.Before(view.last.At) {
		return nil, fmt.Errorf("daily journal clock moved backwards")
	}
	raw, err := json.Marshal(event)
	if err != nil || len(raw) > dailyJobMaxBytes {
		return nil, fmt.Errorf("daily event exceeds byte boundary")
	}
	id := trainingHash(raw)
	path := dailyJobObject(root, id)
	if err := trainingMkdir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if prior, err := trainingRead(path, dailyJobMaxBytes); err == nil {
		if string(prior) != string(raw) {
			return nil, fmt.Errorf("daily object collision")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	} else if err := durablefile.Write(path, raw, 0600); err != nil {
		return nil, err
	}
	head := view.head
	head.Last, head.Count = id, event.Sequence
	indexPath := dailyJobIndex(root, event.Sequence)
	if err := trainingMkdir(filepath.Dir(indexPath)); err != nil {
		return nil, err
	}
	if prior, err := trainingRead(indexPath, 128); err == nil {
		if string(prior) != id+"\n" {
			return nil, fmt.Errorf("daily event index already belongs to another event")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	} else if err := durablefile.Write(indexPath, []byte(id+"\n"), 0600); err != nil {
		return nil, err
	}
	encoded, _ := json.Marshal(head)
	if err := durablefile.Write(filepath.Join(root, "current.json"), encoded, 0600); err != nil {
		return nil, err
	}
	out := &dailyJobView{head: head, last: &event, start: view.start}
	if event.Kind == "start" {
		out.start = &event
	}
	return out, nil
}
