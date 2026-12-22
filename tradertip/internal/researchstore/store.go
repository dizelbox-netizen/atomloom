package researchstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/evidencefile"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

const Schema = "backtest-attempt-v1"

type Store struct {
	root   string
	source sourcebundle.Identity
}
type Attempt struct {
	mu                       sync.Mutex
	store                    *Store
	id, startHash, inputHash string
	finished                 bool
}
type Start struct {
	Schema, Mode, ID, Kind, CodeID, SourceManifest, SourceArchive string
	At                                                            time.Time
}
type Inputs struct {
	Schema, ID, StartHash string
	Objects               map[string]string
}
type Terminal struct {
	Schema, ID, StartHash, InputHash, Status, ResultHash, Reason string
	At                                                           time.Time
}
type Inspection struct {
	Start                                                              Start
	Inputs                                                             *Inputs   `json:",omitempty"`
	Terminal                                                           *Terminal `json:",omitempty"`
	State                                                              string
	ResumeAllowed, LiveAuthorized, EconomicsValidated, RuntimeAttested bool
}

func Hash(raw []byte) string { return evidencefile.Hash(raw) }
func validHash(h string) bool {
	raw, e := hex.DecodeString(h)
	return e == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == h
}
func validID(s string) bool { v, e := uuid.Parse(s); return e == nil && v.String() == s }
func decode(raw []byte, v interface{}) error {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid research record")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// The exact declared source is preserved; verification does not attest its
// completeness, dependencies, compiled binary or active runtime.
func Open(root string, manifest, archive []byte, expected string) (*Store, error) {
	source, e := sourcebundle.Verify(manifest, archive, expected)
	if e != nil {
		return nil, e
	}
	path, e := safePath(root)
	if e != nil {
		return nil, e
	}
	if filepath.Dir(path) == path || filepath.Dir(path) == string(filepath.Separator) {
		return nil, fmt.Errorf("isolated research directory required")
	}
	if e = directory(path); e != nil {
		return nil, e
	}
	for _, sub := range []string{"objects", "attempts"} {
		if e = directory(filepath.Join(path, sub)); e != nil {
			return nil, e
		}
	}
	s := &Store{path, source}
	for _, raw := range [][]byte{manifest, archive} {
		if _, e = s.put(raw); e != nil {
			return nil, e
		}
	}
	return s, nil
}
func (s *Store) CodeID() string { return s.source.ID() }

// OpenExisting is read-only: inspection never creates/replays a session.
func OpenExisting(root string, manifest, archive []byte, expected string) (*Store, error) {
	source, e := sourcebundle.Verify(manifest, archive, expected)
	if e != nil {
		return nil, e
	}
	path, e := safePath(root)
	if e != nil {
		return nil, e
	}
	for _, name := range []string{path, filepath.Join(path, "objects"), filepath.Join(path, "attempts")} {
		if _, e = safePath(name); e != nil {
			return nil, e
		}
		info, e := os.Lstat(name)
		if e != nil {
			return nil, e
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("research store missing")
		}
	}
	s := &Store{root: path, source: source}
	if _, e = s.object(source.ID()); e != nil {
		return nil, e
	}
	if _, e = s.object(source.ArchiveSHA256()); e != nil {
		return nil, e
	}
	return s, nil
}
func (s *Store) object(hash string) ([]byte, error) {
	if !validHash(hash) {
		return nil, fmt.Errorf("invalid object identity")
	}
	raw, e := ReadFile(filepath.Join(s.root, "objects", hash), ObjectMaxBytes)
	if e != nil || Hash(raw) != hash {
		return nil, fmt.Errorf("research object missing or changed")
	}
	return raw, nil
}
func (s *Store) put(raw []byte) (string, error) {
	if len(raw) > ObjectMaxBytes {
		return "", fmt.Errorf("research object budget exceeded")
	}
	hash := Hash(raw)
	path := filepath.Join(s.root, "objects", hash)
	if e := publish(path, raw); e != nil {
		if !os.IsExist(e) {
			return "", e
		}
		previous, e := s.object(hash)
		if e != nil || !bytes.Equal(previous, raw) {
			return "", fmt.Errorf("existing research object differs")
		}
	}
	return hash, nil
}
func (s *Store) Begin(kind string) (*Attempt, error) {
	if !validAttemptKind(kind) {
		return nil, fmt.Errorf("unsupported historical attempt kind")
	}
	if _, e := s.object(s.source.ID()); e != nil {
		return nil, e
	}
	if _, e := s.object(s.source.ArchiveSHA256()); e != nil {
		return nil, e
	}
	id := uuid.NewString()
	path := filepath.Join(s.root, "attempts", id)
	if e := directory(path); e != nil {
		return nil, e
	}
	record := Start{Schema: Schema, Mode: "BACKTEST", ID: id, Kind: kind, CodeID: s.source.ID(), SourceManifest: s.source.ID(), SourceArchive: s.source.ArchiveSHA256(), At: time.Now().UTC()}
	raw, e := json.Marshal(record)
	if e != nil {
		return nil, e
	}
	if e = publish(filepath.Join(path, "started.json"), raw); e != nil {
		return nil, e
	}
	return &Attempt{store: s, id: id, startHash: Hash(raw)}, nil
}
func (a *Attempt) ID() string { return a.id }
func (a *Attempt) Capture(parts map[string][]byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.finished || a.inputHash != "" || len(parts) == 0 || len(parts) > 16 {
		return fmt.Errorf("attempt capture state invalid")
	}
	if e := a.verifyOpen(); e != nil {
		return e
	}
	refs := map[string]string{}
	names := make([]string, 0, len(parts))
	total := 0
	for n, raw := range parts {
		if n == "" || len(n) > 32 {
			return fmt.Errorf("invalid input name")
		}
		for _, c := range n {
			if !(c >= 'a' && c <= 'z' || c == '_') {
				return fmt.Errorf("invalid input name")
			}
		}
		total += len(raw)
		if total > ObjectMaxBytes {
			return fmt.Errorf("attempt input budget exceeded")
		}
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		h, e := a.store.put(parts[n])
		if e != nil {
			return e
		}
		refs[n] = h
	}
	raw, e := json.Marshal(Inputs{Schema: Schema, ID: a.id, StartHash: a.startHash, Objects: refs})
	if e != nil {
		return e
	}
	if e = publish(filepath.Join(a.store.root, "attempts", a.id, "inputs.json"), raw); e != nil {
		return e
	}
	a.inputHash = Hash(raw)
	return nil
}
func (a *Attempt) Finish(status string, result []byte, reason string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.finished || (status != "TESTED" && status != "REJECTED" && status != "FAILED") || len(reason) > 512 || (status == "TESTED" && (a.inputHash == "" || len(result) == 0)) {
		return "", fmt.Errorf("invalid attempt terminal state")
	}
	if status != "FAILED" {
		if e := a.verifyOpen(); e != nil {
			return "", e
		}
	}
	resultHash := ""
	if len(result) > 0 {
		h, e := a.store.put(result)
		if e != nil {
			return "", e
		}
		resultHash = h
	}
	raw, e := json.Marshal(Terminal{Schema: Schema, ID: a.id, StartHash: a.startHash, InputHash: a.inputHash, Status: status, ResultHash: resultHash, Reason: reason, At: time.Now().UTC()})
	if e != nil {
		return "", e
	}
	if e = publish(filepath.Join(a.store.root, "attempts", a.id, "finished.json"), raw); e != nil {
		return "", e
	}
	a.finished = true
	return Hash(raw), nil
}

func (a *Attempt) verifyOpen() error {
	state, e := a.store.Inspect(a.id)
	if e != nil {
		return e
	}
	if state.Terminal != nil {
		return fmt.Errorf("attempt already terminated")
	}
	dir := filepath.Join(a.store.root, "attempts", a.id)
	raw, e := ReadFile(filepath.Join(dir, "started.json"), 1<<20)
	if e != nil || Hash(raw) != a.startHash {
		return fmt.Errorf("STARTED changed during research")
	}
	if a.inputHash != "" {
		raw, e = ReadFile(filepath.Join(dir, "inputs.json"), 1<<20)
		if e != nil || Hash(raw) != a.inputHash {
			return fmt.Errorf("inputs changed during research")
		}
	} else if state.Inputs != nil {
		return fmt.Errorf("unexpected existing input record")
	}
	return nil
}

// Interrupted observations are reported as incomplete, never auto-replayed or
// promoted. Every referenced byte and record transition is checked on inspection.
func (s *Store) Inspect(id string) (Inspection, error) {
	out := Inspection{}
	if !validID(id) {
		return out, fmt.Errorf("invalid attempt identity")
	}
	dir := filepath.Join(s.root, "attempts", id)
	raw, e := ReadFile(filepath.Join(dir, "started.json"), 1<<20)
	if e != nil {
		return out, e
	}
	if e = decode(raw, &out.Start); e != nil {
		return out, e
	}
	st := out.Start
	if st.Schema != Schema || st.Mode != "BACKTEST" || st.ID != id || st.At.IsZero() || st.CodeID != s.source.ID() || st.SourceManifest != st.CodeID || st.SourceArchive != s.source.ArchiveSHA256() || !validAttemptKind(st.Kind) {
		return out, fmt.Errorf("attempt source binding invalid")
	}
	if _, e = s.object(st.SourceManifest); e != nil {
		return out, e
	}
	if _, e = s.object(st.SourceArchive); e != nil {
		return out, e
	}
	startHash := Hash(raw)
	inputHash := ""
	out.State = "STARTED"
	raw, e = ReadFile(filepath.Join(dir, "inputs.json"), 1<<20)
	if e == nil {
		var in Inputs
		if decode(raw, &in) != nil || in.Schema != Schema || in.ID != id || in.StartHash != startHash || len(in.Objects) == 0 || len(in.Objects) > 16 {
			return out, fmt.Errorf("input binding changed")
		}
		for _, hash := range in.Objects {
			if _, e = s.object(hash); e != nil {
				return out, e
			}
		}
		inputHash = Hash(raw)
		out.Inputs = &in
		out.State = "INTERRUPTED_OR_RUNNING"
	} else if !os.IsNotExist(e) {
		return out, e
	}
	raw, e = ReadFile(filepath.Join(dir, "finished.json"), 1<<20)
	if os.IsNotExist(e) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	var end Terminal
	if decode(raw, &end) != nil || end.Schema != Schema || end.ID != id || end.StartHash != startHash || end.InputHash != inputHash || end.At.Before(st.At) || (end.Status != "TESTED" && end.Status != "REJECTED" && end.Status != "FAILED") || (end.Status == "TESTED" && (out.Inputs == nil || end.ResultHash == "")) {
		return out, fmt.Errorf("terminal binding changed")
	}
	if end.ResultHash != "" {
		if _, e = s.object(end.ResultHash); e != nil {
			return out, e
		}
	}
	out.Terminal = &end
	out.State = end.Status
	return out, nil
}

func validAttemptKind(kind string) bool {
	switch kind {
	case "BASKET", "PORTFOLIO", "SIGNAL_CACHE", "BASKET_DIAGNOSTIC", "GRID_SELECTION", "STOCK_RESEARCH", "STOCK_SELECTION", "STOCK_POLICY_REPLAY", "OFFLINE_STOCK_RESEARCH", "EXECUTION_RESOLUTION", "EXECUTION_PORTFOLIO", "ENTRY_ECONOMICS":
		return true
	}
	return false
}
func (s *Store) Object(hash string) ([]byte, error) { return s.object(hash) }
func (s *Store) List(limit int) ([]string, error) {
	if limit <= 0 || limit > 10000 {
		return nil, fmt.Errorf("bounded attempt listing required")
	}
	path := filepath.Join(s.root, "attempts")
	if _, e := safePath(path); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(path)
	if e != nil {
		return nil, e
	}
	if len(entries) > limit {
		return nil, fmt.Errorf("attempt listing exceeds budget")
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !validID(entry.Name()) || !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unexpected attempt entry")
		}
		ids = append(ids, entry.Name())
	}
	sort.Strings(ids)
	return ids, nil
}
