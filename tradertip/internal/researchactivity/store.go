// Package researchactivity stores immutable copies of research evidence and
// derives a read-only view. It cannot execute experiments or authorize trading.
package researchactivity

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

const (
	Schema           = "research-activity-v1"
	Directory        = "research/activity"
	MaxRecords       = 2048
	MaxObjectBytes   = 4 << 20
	maxSnapshotBytes = 24 << 20
)

type Ref struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type Input struct {
	Schema  string         `json:"schema"`
	Kind    string         `json:"kind"`
	Title   string         `json:"title"`
	Sources map[string]Ref `json:"sources"`
}
type record struct {
	Schema     string         `json:"schema"`
	BindingID  string         `json:"bindingID"`
	ImportedAt time.Time      `json:"importedAt"`
	Input      Input          `json:"input"`
	Captured   map[string]Ref `json:"captured"`
}
type Entry struct {
	ID         string         `json:"id"`
	BindingID  string         `json:"bindingID"`
	Kind       string         `json:"kind"`
	Title      string         `json:"title"`
	ImportedAt time.Time      `json:"importedAt"`
	State      string         `json:"state"`
	Issue      string         `json:"issue,omitempty"`
	Sources    map[string]Ref `json:"sources,omitempty"`
	Facts      *Facts         `json:"facts,omitempty"`
}
type View struct {
	Schema               string  `json:"schema"`
	ReadOnly             bool    `json:"readOnly"`
	State                string  `json:"state"`
	Records              int     `json:"records"`
	Offset               int     `json:"offset"`
	Limit                int     `json:"limit"`
	NextOffset           *int    `json:"nextOffset"`
	Items                []Entry `json:"items"`
	Issues               int     `json:"issues"`
	DuplicateBindings    int     `json:"duplicateBindings"`
	CompletePageCoverage bool    `json:"completePageCoverage"`
	ValidatedOOS         bool    `json:"validatedOOS"`
	ExecutionAuthorized  bool    `json:"executionAuthorized"`
	LiveApproved         bool    `json:"liveApproved"`
}

func Hash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func digest(s string) bool {
	raw, e := hex.DecodeString(s)
	return e == nil && len(raw) == 32 && hex.EncodeToString(raw) == s
}
func decode(raw []byte, v any) error {
	if len(raw) == 0 || len(raw) > MaxObjectBytes || strictjson.Check(raw) != nil {
		return fmt.Errorf("activity JSON invalid or outside budget")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("activity schema invalid")
	}
	return nil
}
func sourcePath(s string) bool {
	if len(s) > 512 || !strings.HasPrefix(s, "research/") || path.Clean(s) != s || strings.Contains(s, "\\") {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
				return false
			}
		}
	}
	return true
}
func cleanRoot(root string) (string, error) {
	abs, e := filepath.Abs(root)
	if e != nil || filepath.Dir(abs) == abs {
		return "", fmt.Errorf("activity project root invalid")
	}
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") || filepath.Base(p) == "Library" {
			return "", fmt.Errorf("activity root restricted")
		}
		s, e := os.Lstat(p)
		if e != nil {
			return "", fmt.Errorf("activity project root unavailable")
		}
		if !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("activity directory invalid or linked")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return abs, nil
}
func validateInput(in Input) error {
	if in.Schema != Schema || in.Kind != "ENGINEERING" && in.Kind != "DIAGNOSTIC" && in.Kind != "BACKTEST" || len(in.Title) == 0 || len(in.Title) > 240 || !utf8.ValidString(in.Title) || len(in.Sources) < 2 || len(in.Sources) > 9 {
		return fmt.Errorf("activity import invalid")
	}
	for _, r := range in.Title {
		if unicode.IsControl(r) {
			return fmt.Errorf("activity title invalid")
		}
	}
	allowed := map[string]bool{"result": true, "evidence": true, "code": true, "summary": true, "targeted": true, "registration": true, "browser0": true, "browser1": true, "browser2": true}
	for key, ref := range in.Sources {
		if !allowed[key] || !sourcePath(ref.Path) || !digest(ref.SHA256) {
			return fmt.Errorf("activity source invalid")
		}
	}
	for _, key := range []string{"result", "evidence"} {
		if _, ok := in.Sources[key]; !ok {
			return fmt.Errorf("activity source absent")
		}
	}
	if in.Kind == "ENGINEERING" {
		if _, ok := in.Sources["code"]; !ok {
			return fmt.Errorf("engineering code identity absent")
		}
	}
	if in.Kind == "BACKTEST" {
		if _, ok := in.Sources["registration"]; !ok {
			return fmt.Errorf("backtest registration absent")
		}
	}
	return nil
}
func binding(in Input) string {
	raw, _ := json.Marshal(struct {
		Kind    string
		Sources map[string]Ref
	}{in.Kind, in.Sources})
	return Hash(raw)
}
func ParseInput(raw []byte) (Input, error) {
	var in Input
	if err := decode(raw, &in); err != nil {
		return in, err
	}
	return in, validateInput(in)
}

type snapshot struct {
	refs    map[string]Ref
	objects map[string][]byte
	total   int
}

func (s *snapshot) add(key string, ref Ref, raw []byte) error {
	if len(s.refs) >= 64 || len(raw) > MaxObjectBytes || s.total > maxSnapshotBytes-len(raw) || Hash(raw) != ref.SHA256 {
		return fmt.Errorf("activity snapshot outside budget or changed")
	}
	if _, ok := s.refs[key]; ok {
		return fmt.Errorf("duplicate activity source role")
	}
	s.refs[key] = ref
	s.objects[key] = raw
	s.total += len(raw)
	return nil
}
func capture(root string, in Input) (*snapshot, error) {
	s := &snapshot{refs: map[string]Ref{}, objects: map[string][]byte{}}
	for key, ref := range in.Sources {
		raw, e := researchstore.ReadFile(filepath.Join(root, filepath.FromSlash(ref.Path)), MaxObjectBytes)
		if e != nil {
			return nil, fmt.Errorf("activity source unavailable")
		}
		if e = s.add(key, ref, raw); e != nil {
			return nil, e
		}
	}
	for _, role := range []string{"result", "targeted"} {
		if in.Kind != "ENGINEERING" {
			break
		}
		raw, ok := s.objects[role]
		if !ok {
			continue
		}
		commands, e := parseCommands(raw)
		if e != nil {
			return nil, e
		}
		for _, c := range commands {
			ref := Ref{path.Join(path.Dir(s.refs[role].Path), c.Name+".log"), c.LogSHA256}
			raw, e := researchstore.ReadFile(filepath.Join(root, filepath.FromSlash(ref.Path)), MaxObjectBytes)
			if e != nil {
				return nil, fmt.Errorf("activity command log unavailable")
			}
			if e = s.add(role+".log."+c.Name, ref, raw); e != nil {
				return nil, e
			}
		}
	}
	if e := validateEvidence(in, s); e != nil {
		return nil, e
	}
	return s, nil
}
func validateEvidence(in Input, s *snapshot) error {
	var inventory map[string]string
	if strictjson.Check(s.objects["evidence"]) != nil || json.Unmarshal(s.objects["evidence"], &inventory) != nil || len(inventory) == 0 || len(inventory) > 20000 {
		return fmt.Errorf("activity evidence manifest invalid")
	}
	base := path.Dir(in.Sources["evidence"].Path)
	for role, ref := range s.refs {
		if role == "evidence" {
			continue
		}
		prefix := base + "/"
		if !strings.HasPrefix(ref.Path, prefix) || inventory[strings.TrimPrefix(ref.Path, prefix)] != ref.SHA256 {
			return fmt.Errorf("activity source not bound to evidence manifest")
		}
	}
	return nil
}
func persist(dir, name string, raw []byte) error {
	target := filepath.Join(dir, name)
	if previous, e := researchstore.ReadFile(target, MaxObjectBytes); e == nil {
		if !bytes.Equal(previous, raw) {
			return fmt.Errorf("activity immutable object differs")
		}
		return nil
	} else if !os.IsNotExist(e) {
		if _, e := os.Lstat(target); !os.IsNotExist(e) {
			return fmt.Errorf("activity immutable object unavailable")
		}
	}
	f, e := os.CreateTemp(dir, "pending-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = f.Chmod(0600); e != nil {
		return e
	}
	n, e := f.Write(raw)
	if e != nil || n != len(raw) {
		return io.ErrShortWrite
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Link(f.Name(), target); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

// Publish snapshots a completed producer result. It never runs its commands.
// Binding deduplication is serialized; records and evidence objects are immutable.
func Publish(root string, in Input, now time.Time) (Entry, error) {
	if e := validateInput(in); e != nil {
		return Entry{}, e
	}
	if now.IsZero() || now.After(time.Now().Add(time.Minute)) {
		return Entry{}, fmt.Errorf("activity observation time absent")
	}
	root, e := cleanRoot(root)
	if e != nil {
		return Entry{}, e
	}
	snap, e := capture(root, in)
	if e != nil {
		return Entry{}, e
	}
	facts, state, e := project(in, snap)
	if e != nil {
		return Entry{}, e
	}
	base := filepath.Join(root, filepath.FromSlash(Directory))
	for _, dir := range []string{filepath.Join(root, "research"), base, filepath.Join(base, "objects"), filepath.Join(base, "records")} {
		if e = ensureDirectory(dir); e != nil {
			return Entry{}, e
		}
	}
	unlock, e := writerLock(filepath.Join(base, "writer.lock"))
	if e != nil {
		return Entry{}, e
	}
	defer unlock()
	records, issues, e := listRecords(base, now)
	if e != nil {
		return Entry{}, e
	}
	if issues > 0 {
		return Entry{}, fmt.Errorf("activity catalogue has invalid records")
	}
	key := binding(in)
	for _, v := range records {
		if v.doc.BindingID == key {
			saved, e := loadSnapshot(base, v.doc)
			if e != nil {
				return Entry{}, e
			}
			storedFacts, storedState, e := project(v.doc.Input, saved)
			if e != nil {
				return Entry{}, e
			}
			return entry(v, &storedFacts, storedState), nil
		}
	}
	if len(records) >= MaxRecords {
		return Entry{}, fmt.Errorf("activity record budget exhausted")
	}
	for role, raw := range snap.objects {
		if e = persist(filepath.Join(base, "objects"), snap.refs[role].SHA256, raw); e != nil {
			return Entry{}, e
		}
	}
	doc := record{Schema: Schema, BindingID: key, ImportedAt: now.UTC(), Input: in, Captured: snap.refs}
	raw, e := json.Marshal(doc)
	if e != nil || len(raw) > 64<<10 {
		return Entry{}, fmt.Errorf("activity record invalid or oversized")
	}
	id := Hash(raw)
	if e = persist(filepath.Join(base, "records"), id+".json", raw); e != nil {
		return Entry{}, e
	}
	return entry(stored{id, doc}, &facts, state), nil
}

type stored struct {
	id  string
	doc record
}

func entry(v stored, facts *Facts, state string) Entry {
	return Entry{ID: v.id, BindingID: v.doc.BindingID, Kind: v.doc.Input.Kind, Title: v.doc.Input.Title, ImportedAt: v.doc.ImportedAt, State: state, Sources: v.doc.Captured, Facts: facts}
}
func listRecords(base string, now time.Time) ([]stored, int, error) {
	if _, e := cleanRoot(filepath.Join(base, "records")); e != nil {
		return nil, 0, e
	}
	dir, e := os.Open(filepath.Join(base, "records"))
	if e != nil {
		return nil, 0, e
	}
	defer dir.Close()
	names, e := dir.Readdirnames(MaxRecords + 1)
	if e != nil && e != io.EOF {
		return nil, 0, e
	}
	if len(names) > MaxRecords {
		return nil, 0, fmt.Errorf("activity record budget exceeded")
	}
	items := []stored{}
	issues := 0
	for _, name := range names {
		if strings.HasPrefix(name, "pending-") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if name != id+".json" || !digest(id) {
			issues++
			continue
		}
		raw, e := researchstore.ReadFile(filepath.Join(base, "records", name), 64<<10)
		var r record
		if e != nil || Hash(raw) != id || decode(raw, &r) != nil || r.Schema != Schema || validateInput(r.Input) != nil || r.BindingID != binding(r.Input) || r.ImportedAt.IsZero() || r.ImportedAt.After(now.Add(time.Minute)) || len(r.Captured) < len(r.Input.Sources) || len(r.Captured) > 64 {
			issues++
			continue
		}
		valid := true
		for role, ref := range r.Captured {
			if !sourcePath(ref.Path) || !digest(ref.SHA256) || !(role == "result" || role == "targeted" || role == "code" || role == "evidence" || role == "summary" || role == "registration" || role == "browser0" || role == "browser1" || role == "browser2" || strings.HasPrefix(role, "result.log.") || strings.HasPrefix(role, "targeted.log.")) {
				valid = false
				break
			}
		}
		for role, ref := range r.Input.Sources {
			if r.Captured[role] != ref {
				valid = false
			}
		}
		if !valid {
			issues++
			continue
		}
		items = append(items, stored{id, r})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].doc.ImportedAt.Equal(items[j].doc.ImportedAt) {
			return items[i].id < items[j].id
		}
		return items[i].doc.ImportedAt.Before(items[j].doc.ImportedAt)
	})
	return items, issues, nil
}

func Load(root string, offset, limit int, kind string, now time.Time) (View, error) {
	v := View{Schema: Schema, ReadOnly: true, State: "NOT_INITIALIZED", Offset: offset, Limit: limit, Items: []Entry{}}
	if offset < 0 || offset > MaxRecords || limit < 1 || limit > 50 || kind != "" && kind != "ENGINEERING" && kind != "DIAGNOSTIC" && kind != "BACKTEST" {
		return v, fmt.Errorf("activity query invalid")
	}
	root, e := cleanRoot(root)
	if e != nil {
		return v, e
	}
	base := filepath.Join(root, filepath.FromSlash(Directory))
	if _, e = cleanRoot(base); e != nil {
		return v, e
	}
	v.State = "UNAVAILABLE"
	items, issues, e := listRecords(base, now)
	if e != nil {
		return v, e
	}
	v.Issues = issues
	seen := map[string]bool{}
	unique := []stored{}
	for _, s := range items {
		if seen[s.doc.BindingID] {
			v.DuplicateBindings++
			continue
		}
		seen[s.doc.BindingID] = true
		if kind == "" || s.doc.Input.Kind == kind {
			unique = append(unique, s)
		}
	}
	v.Records = len(unique)
	v.State = "EMPTY"
	if len(unique) > 0 {
		v.State = "RECORDED"
	}
	for i := len(unique) - 1 - offset; i >= 0 && len(v.Items) < limit; i-- {
		s := unique[i]
		snap, captureErr := loadSnapshot(base, s.doc)
		var facts Facts
		state := "UNAVAILABLE"
		if captureErr == nil {
			facts, state, captureErr = project(s.doc.Input, snap)
		}
		row := entry(s, nil, "UNAVAILABLE")
		if captureErr != nil {
			row.Issue = "saved_evidence_unavailable"
			v.Issues++
		} else {
			row.Facts = &facts
			row.State = state
		}
		v.Items = append(v.Items, row)
	}
	if offset+len(v.Items) < v.Records {
		next := offset + len(v.Items)
		v.NextOffset = &next
	}
	v.CompletePageCoverage = offset == 0 && v.NextOffset == nil && kind == "" && v.Issues == 0
	if v.Issues > 0 {
		v.State = "PARTIAL"
	}
	return v, nil
}
func (s *snapshot) addLoaded(role string, raw []byte) error {
	if s.total > maxSnapshotBytes-len(raw) || Hash(raw) != s.refs[role].SHA256 {
		return fmt.Errorf("activity saved object changed or too large")
	}
	s.objects[role] = raw
	s.total += len(raw)
	return nil
}

func ensureDirectory(dir string) error {
	if _, e := os.Lstat(dir); os.IsNotExist(e) {
		if _, e = cleanRoot(filepath.Dir(dir)); e != nil {
			return e
		}
		if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
			return e
		}
	}
	_, e := cleanRoot(dir)
	return e
}
func loadSnapshot(base string, doc record) (*snapshot, error) {
	snap := &snapshot{refs: doc.Captured, objects: map[string][]byte{}}
	for role, ref := range snap.refs {
		raw, e := researchstore.ReadFile(filepath.Join(base, "objects", ref.SHA256), MaxObjectBytes)
		if e != nil {
			return nil, fmt.Errorf("activity saved object unavailable")
		}
		if e = snap.addLoaded(role, raw); e != nil {
			return nil, e
		}
	}
	if e := validateEvidence(doc.Input, snap); e != nil {
		return nil, e
	}
	return snap, nil
}
