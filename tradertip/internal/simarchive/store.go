// Package simarchive publishes complete diagnostic simulation reports. Content
// hashes bind stored bytes, not financial validity or execution authority.
package simarchive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

const (
	Schema          = "simulation-report-bundle-v1"
	SelectionSchema = "simulation-report-selection-v1"
	Directory       = "simulation-reports"
	MarkerName      = "simulation-reports-format.json"
	MaxBytes        = 64 << 20 // storage bound, never a trading/risk parameter
	maxFiles        = 512
)

type Reference struct {
	Schema string `json:"schema"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

type bundle struct {
	Schema string                     `json:"schema"`
	Files  map[string]json.RawMessage `json:"files"`
}

// Snapshot owns a complete copy read from a single selection. Callers must
// consume this snapshot rather than independently re-read each selected file.
type Snapshot struct {
	Reference Reference
	Files     map[string]json.RawMessage
}

func hash(raw []byte) string { value := sha256.Sum256(raw); return hex.EncodeToString(value[:]) }

func regularDir(path string, create bool) error {
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("simarchive: non-regular directory %s", path)
	}
	if create {
		parent, err := os.Open(filepath.Dir(path))
		if err != nil {
			return err
		}
		err = parent.Sync()
		closeErr := parent.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// A bounded inode snapshot rejects symlinks and in-place changes. Replacing a
// pathname after open is safe: the complete old inode remains readable.
// Directory access still assumes a locally controlled filesystem, not hostile
// concurrent mutation of every ancestor by another operating-system user.
var errSnapshotReplaced = errors.New("simarchive: file replaced before read")

func readFile(path string, limit int64) ([]byte, error) {
	return readFileWithOpener(path, limit, os.Open)
}

// Atomic publishers may replace the path before open. Retry that transition
// only, never malformed content, oversized files, links or in-place changes.
func readFileWithOpener(path string, limit int64, open func(string) (*os.File, error)) ([]byte, error) {
	for attempt := 0; attempt < 8; attempt++ {
		raw, err := readFileSnapshot(path, limit, open)
		if !errors.Is(err, errSnapshotReplaced) {
			return raw, err
		}
	}
	return nil, fmt.Errorf("%w: %s", errSnapshotReplaced, path)
}

func readFileSnapshot(path string, limit int64, open func(string) (*os.File, error)) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > limit {
		return nil, fmt.Errorf("simarchive: non-regular or oversized file %s", path)
	}
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, opened) {
		return nil, fmt.Errorf("%w: %s", errSnapshotReplaced, path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || int64(len(raw)) != before.Size() || int64(len(raw)) > limit {
		return nil, fmt.Errorf("simarchive: file changed during read %s", path)
	}
	return raw, nil
}

func validName(name string) bool {
	if name == "summary.json" || name == "bootstrap.json" {
		return true
	}
	if !strings.HasPrefix(name, "trades/") || !strings.HasSuffix(name, ".json") {
		return false
	}
	month := strings.TrimSuffix(strings.TrimPrefix(name, "trades/"), ".json")
	at, err := time.Parse("2006-01", month)
	return err == nil && at.Format("2006-01") == month
}

func validateFiles(files map[string]json.RawMessage) error {
	if len(files) < 2 || len(files) > maxFiles || len(files["summary.json"]) == 0 || len(files["bootstrap.json"]) == 0 {
		return errors.New("simarchive: incomplete/oversized report file set")
	}
	total := 0
	for name, raw := range files {
		total += len(raw)
		if !validName(name) || total > MaxBytes {
			return errors.New("simarchive: invalid file name or oversized report")
		}
		trimmed := bytes.TrimSpace(raw)
		want := byte('{')
		if strings.HasPrefix(name, "trades/") {
			want = '['
		}
		if len(trimmed) == 0 || trimmed[0] != want {
			return fmt.Errorf("simarchive: invalid report type %s", name)
		}
		if err := strictjson.Check(raw); err != nil {
			return fmt.Errorf("simarchive: invalid %s: %w", name, err)
		}
	}
	var summary, bootstrap struct {
		Trades *int `json:"trades"`
	}
	if json.Unmarshal(files["summary.json"], &summary) != nil || json.Unmarshal(files["bootstrap.json"], &bootstrap) != nil ||
		summary.Trades == nil || bootstrap.Trades == nil || *summary.Trades < 0 || *summary.Trades != *bootstrap.Trades {
		return errors.New("simarchive: summary/bootstrap counts unavailable or inconsistent")
	}
	count := 0
	for name, raw := range files {
		if !strings.HasPrefix(name, "trades/") {
			continue
		}
		var records []json.RawMessage
		if err := json.Unmarshal(raw, &records); err != nil {
			return err
		}
		count += len(records)
	}
	if count != *summary.Trades {
		return errors.New("simarchive: selected monthly records do not match summary")
	}
	return nil
}

func exactFields(raw []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != len(names) {
		return errors.New("simarchive: unexpected JSON fields")
	}
	for _, name := range names {
		if len(fields[name]) == 0 {
			return errors.New("simarchive: missing canonical JSON field")
		}
	}
	return nil
}

func markerBytes() []byte { return []byte(`{"schema":"` + Schema + `"}`) }

// Publish first persists a complete content-addressed object, then durably
// replaces one selected pointer. Any error can leave an unselected object.
// An error after pointer rename may mean the complete new report is selected;
// callers must re-read selection and must never claim all errors rolled back.
func Publish(dataRoot string, files map[string]json.RawMessage) (Reference, error) {
	return publish(dataRoot, files, nil)
}

func publish(dataRoot string, files map[string]json.RawMessage, boundary func(string) error) (Reference, error) {
	if dataRoot == "" {
		return Reference{}, errors.New("simarchive: empty data root")
	}
	if err := validateFiles(files); err != nil {
		return Reference{}, err
	}
	raw, err := json.Marshal(bundle{Schema: Schema, Files: files})
	if err != nil || len(raw) > MaxBytes {
		return Reference{}, errors.New("simarchive: report serialization/size failure")
	}
	ref := Reference{Schema: SelectionSchema, SHA256: hash(raw), Bytes: len(raw)}
	root := filepath.Join(dataRoot, "tune", Directory)
	for _, dir := range []string{dataRoot, filepath.Join(dataRoot, "tune"), root, filepath.Join(root, "objects")} {
		if err := regularDir(dir, true); err != nil {
			return ref, err
		}
	}
	marker := filepath.Join(dataRoot, "tune", MarkerName)
	if raw, err := readFile(marker, 4096); err == nil {
		if !bytes.Equal(raw, markerBytes()) {
			return ref, errors.New("simarchive: invalid persistent format marker")
		}
	} else if !os.IsNotExist(err) {
		return ref, err
	} else if err := durablefile.Write(marker, markerBytes(), 0600); err != nil {
		return ref, err
	}
	object := filepath.Join(root, "objects", ref.SHA256+".json")
	if existing, err := readFile(object, MaxBytes); err == nil {
		if !bytes.Equal(existing, raw) {
			return ref, errors.New("simarchive: content-addressed object mismatch")
		}
	} else if !os.IsNotExist(err) {
		return ref, err
	} else if err := durablefile.Write(object, raw, 0600); err != nil {
		return ref, err
	}
	if boundary != nil {
		if err := boundary("after_object"); err != nil {
			return ref, err
		}
	}
	selection, err := json.Marshal(ref)
	if err != nil {
		return ref, err
	}
	selected := filepath.Join(root, "selected.json")
	if info, err := os.Lstat(selected); err == nil && !info.Mode().IsRegular() {
		return ref, errors.New("simarchive: selected pointer is not a regular file")
	} else if err != nil && !os.IsNotExist(err) {
		return ref, err
	}
	if boundary != nil {
		if err := boundary("before_select"); err != nil {
			return ref, err
		}
	}
	if err := durablefile.Write(selected, selection, 0600); err != nil {
		return ref, err
	}
	if boundary != nil {
		if err := boundary("after_select"); err != nil {
			return ref, err
		}
	}
	return ref, nil
}

// Read returns nil,nil only if both the namespace and persistent format marker
// are absent. A missing/corrupt managed selection is never legacy fallback.
// An interrupted first publication can therefore require explicit recovery.
func Read(dataRoot string) (*Snapshot, error) {
	if dataRoot == "" {
		return nil, errors.New("simarchive: empty data root")
	}
	root := filepath.Join(dataRoot, "tune", Directory)
	for _, dir := range []string{dataRoot, filepath.Join(dataRoot, "tune")} {
		if err := regularDir(dir, false); err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
	}
	marker, markerErr := readFile(filepath.Join(dataRoot, "tune", MarkerName), 4096)
	if markerErr != nil && !os.IsNotExist(markerErr) {
		return nil, markerErr
	}
	if markerErr == nil && !bytes.Equal(marker, markerBytes()) {
		return nil, errors.New("simarchive: invalid persistent format marker")
	}
	if err := regularDir(root, false); err != nil {
		if os.IsNotExist(err) && os.IsNotExist(markerErr) {
			return nil, nil
		}
		return nil, fmt.Errorf("simarchive: managed report directory unavailable: %w", err)
	}
	if markerErr != nil {
		return nil, errors.New("simarchive: report format marker unavailable")
	}
	raw, err := readFile(filepath.Join(root, "selected.json"), 4096)
	if err != nil {
		return nil, fmt.Errorf("simarchive: selected report unavailable: %w", err)
	}
	if err := strictjson.Check(raw); err != nil {
		return nil, err
	}
	if err := exactFields(raw, "schema", "sha256", "bytes"); err != nil {
		return nil, err
	}
	var ref Reference
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&ref); err != nil {
		return nil, err
	}
	id, err := hex.DecodeString(ref.SHA256)
	if err != nil || len(id) != sha256.Size || strings.ToLower(ref.SHA256) != ref.SHA256 || ref.Schema != SelectionSchema || ref.Bytes <= 0 || ref.Bytes > MaxBytes {
		return nil, errors.New("simarchive: invalid selected report identity")
	}
	if err := regularDir(filepath.Join(root, "objects"), false); err != nil {
		return nil, err
	}
	raw, err = readFile(filepath.Join(root, "objects", ref.SHA256+".json"), MaxBytes)
	if err != nil {
		return nil, err
	}
	if len(raw) != ref.Bytes || hash(raw) != ref.SHA256 {
		return nil, errors.New("simarchive: selected report hash/size mismatch")
	}
	if err := strictjson.Check(raw); err != nil {
		return nil, err
	}
	if err := exactFields(raw, "schema", "files"); err != nil {
		return nil, err
	}
	var report bundle
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&report); err != nil {
		return nil, err
	}
	if report.Schema != Schema {
		return nil, errors.New("simarchive: unsupported report schema")
	}
	if err := validateFiles(report.Files); err != nil {
		return nil, err
	}
	return &Snapshot{Reference: ref, Files: report.Files}, nil
}
