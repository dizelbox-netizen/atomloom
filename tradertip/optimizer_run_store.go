package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/durablefile"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

const optimizerRunHead = "opt-run-current.json"
const optimizerRunLegacyVersion = 1
const optimizerRunVersion = 2

var errOptimizerRunBusy = errors.New("оптимизатор уже выполняется для этого каталога")
var errOptimizerRecoveryEvidenceInvalid = errors.New("optimizer recovery evidence is invalid")
var errOptimizerReportRecovered = errors.New("отчёт автонастройки восстановлен")

func lockOptimizerRuns(root string, create bool) (*os.File, error) {
	return lockOptimizerFile(root, "opt-run.lock", create, errOptimizerRunBusy)
}

type optimizerRunStart struct {
	SandboxLimits *optimizerSandboxLimits `json:"sandboxLimits,omitempty"`
	Version       int                     `json:"version"`
	ID            string                  `json:"id"`
	RetryOf       string                  `json:"retryOf,omitempty"`
	StartedAt     time.Time               `json:"startedAt"`
	Days          int                     `json:"days"`
	Top           int                     `json:"top"`
	Configuration optCfg                  `json:"configuration"`
	Source        *optimizerArchiveView   `json:"source,omitempty"`
}

type optimizerRunResult struct {
	Version      int             `json:"version"`
	StartSHA256  string          `json:"startSha256"`
	ReportSHA256 string          `json:"reportSha256"`
	Report       json.RawMessage `json:"report"`
}

type optimizerRunCommit struct {
	Version        int    `json:"version"`
	StartSHA256    string `json:"startSha256"`
	ArtifactSHA256 string `json:"artifactSha256"`
}

type optimizerRunStore struct {
	root, id, startHash string
	lock                *os.File
	start               optimizerRunStart
}

func validOptimizerRunID(id string) bool {
	v, err := uuid.Parse(id)
	return err == nil && v != uuid.Nil && v.String() == id
}

func optimizerRunFile(id, name string) string {
	return filepath.Join("opt-runs", id, name)
}

func beginOptimizerRun(root string, start optimizerRunStart) (_ *optimizerRunStore, err error) {
	if !validOptimizerRunID(start.ID) {
		return nil, fmt.Errorf("invalid optimizer run ID")
	}
	lock, err := lockOptimizerRuns(root, true)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			lock.Close()
		}
	}()
	if start.RetryOf != "" {
		previous, err := optimizerStartForRetry(root, start)
		if err != nil {
			return nil, err
		}
		start.Days, start.Top, start.Configuration = previous.Days, previous.Top, previous.Configuration
	}
	// Once the head moves, startup recovery can no longer find this staged
	// report. Finish publication under the same lock before moving it.
	restored, err := recoverOptimizerRunLocked(root)
	if err != nil && !errors.Is(err, errOptimizerRecoveryEvidenceInvalid) {
		return nil, fmt.Errorf("не удалось завершить запись предыдущего отчёта: %w", err)
	}
	if restored != "" && restored == start.RetryOf {
		return nil, errOptimizerReportRecovered
	}
	start.Version, start.StartedAt = optimizerRunVersion, time.Now().UTC()
	raw, err := json.Marshal(start)
	if err != nil {
		return nil, err
	}
	if err := writeNewOptimizerRunFile(root, optimizerRunFile(start.ID, "start.json"), raw); err != nil {
		return nil, err
	}
	head, err := optimizerPath(root, optimizerRunHead)
	if err != nil {
		return nil, err
	}
	// Persist the newly created run directory before publishing a head that
	// references its start record. Writing the head syncs the tune directory.
	if err := durablefile.SyncDir(filepath.Join(filepath.Dir(head), "opt-runs")); err != nil {
		return nil, err
	}
	if err := durablefile.SyncDir(root); err != nil {
		return nil, err
	}
	if err := durablefile.Write(head, raw, 0600); err != nil {
		return nil, err
	}
	return &optimizerRunStore{root: root, id: start.ID, startHash: researchstore.Hash(raw), lock: lock, start: start}, nil
}

// The caller holds the writer lock for both this check and registering the retry.
func optimizerStartForRetry(root string, next optimizerRunStart) (optimizerRunStart, error) {
	var previous optimizerRunStart
	current, err := readStoredOptimizerRun(root, "")
	if err != nil {
		return previous, err
	}
	if current == nil || !current.Interrupted || current.RunID != next.RetryOf || current.Configuration == nil {
		return previous, fmt.Errorf("повтор возможен для последнего прерванного расчёта")
	}
	if next.Source == nil || !reflect.DeepEqual(current.Source, next.Source) {
		return previous, fmt.Errorf("для повтора нужен тот же зарегистрированный архив свечей")
	}
	if !reflect.DeepEqual(current.SandboxLimits, next.SandboxLimits) {
		return previous, fmt.Errorf("лимиты песочницы изменились после прерванного расчёта")
	}
	raw, err := readOptimizerFile(root, optimizerRunFile(current.RunID, "start.json"))
	if err != nil {
		return previous, err
	}
	previous, err = parseOptimizerRunStart(raw, current.RunID)
	if err != nil {
		return previous, err
	}
	if previous.Days != current.Days || previous.RetryOf != current.RetryOf ||
		!reflect.DeepEqual(previous.Configuration, *current.Configuration) || !reflect.DeepEqual(previous.Source, next.Source) ||
		!reflect.DeepEqual(previous.SandboxLimits, next.SandboxLimits) {
		return previous, fmt.Errorf("запись прерванного расчёта изменилась при чтении")
	}
	if previous.Configuration.RandomSeed == "" {
		return previous, fmt.Errorf("начальное состояние генератора не было сохранено")
	}
	if previous.Configuration.Mode != "layered" || previous.Days < 1 || previous.Days > next.Source.CalendarDays ||
		previous.Top < 1 || previous.Top > len(next.Source.Tickers) {
		return previous, fmt.Errorf("параметры прерванного расчёта выходят за пределы архива")
	}
	return previous, nil
}

// Callers hold the directory's writer lock. A version is never replaced.
func writeNewOptimizerRunFile(root, name string, raw []byte) error {
	path, err := optimizerPath(root, name)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("optimizer version already exists")
		}
		return err
	}
	return durablefile.Write(path, raw, 0600)
}

func (s *optimizerRunStore) Save(st optState) error {
	commit, err := s.writeReport(st)
	if err != nil {
		return err
	}
	return writeOptimizerRunCommit(s.root, s.id, commit)
}

func writeOptimizerRunCommit(root, id string, commit optimizerRunCommit) error {
	raw, err := json.Marshal(commit)
	if err != nil {
		return err
	}
	return writeNewOptimizerRunFile(root, optimizerRunFile(id, "commit.json"), raw)
}

// recoverOptimizerRun is called at startup before serving the trading dashboard.
// A process may have exited after staging the report but before publishing it.
func recoverOptimizerRun(root string) (string, error) {
	headPath, err := optimizerPath(root, optimizerRunHead)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(headPath); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	lock, err := lockOptimizerRuns(root, true)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	return recoverOptimizerRunLocked(root)
}

// The caller holds the optimizer writer lock until the recovery and any head
// update finish. An invalid staged report remains available for diagnosis.
func recoverOptimizerRunLocked(root string) (string, error) {
	head, id, err := readOptimizerRunHead(root)
	if err != nil || head == nil {
		return "", err
	}
	start, err := parseOptimizerRunStart(head, id)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errOptimizerRecoveryEvidenceInvalid, err)
	}
	if start.Version != optimizerRunVersion {
		return "", nil
	}
	dir, err := optimizerPath(root, optimizerRunFile(id, ""))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(filepath.Join(dir, "commit.json")); !os.IsNotExist(err) {
		return "", err
	}
	startRaw, err := readOptimizerFile(root, optimizerRunFile(id, "start.json"))
	if err != nil {
		return "", err
	}
	if !bytes.Equal(head, startRaw) {
		return "", fmt.Errorf("%w: optimizer run start record differs from its head", errOptimizerRecoveryEvidenceInvalid)
	}

	name := optimizerRunFile(id, "report.json")
	path := filepath.Join(dir, "report.json")
	named, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if !named.Mode().IsRegular() || named.Size() > researchstore.ObjectMaxBytes {
		return "", fmt.Errorf("%w: invalid or oversized staged optimizer report", errOptimizerRecoveryEvidenceInvalid)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(opened, named) {
		return "", fmt.Errorf("optimizer report file changed during recovery")
	}
	terminal, err := readOptimizerArtifact(f, name)
	if err != nil {
		return "", err
	}
	startHash := researchstore.Hash(startRaw)
	if _, err := parseOptimizerRunReport(start, startHash, terminal); err != nil {
		return "", fmt.Errorf("%w: %w", errOptimizerRecoveryEvidenceInvalid, err)
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := durablefile.SyncDir(dir); err != nil {
		return "", err
	}
	commit := optimizerRunCommit{optimizerRunVersion, startHash, researchstore.Hash(terminal)}
	if err := writeOptimizerRunCommit(root, id, commit); err != nil {
		return "", err
	}
	return id, nil
}

// A report can become visible before durablefile.Write returns. Only a
// successful write (including the directory sync) permits publication.
func (s *optimizerRunStore) writeReport(st optState) (optimizerRunCommit, error) {
	var start optimizerRunStart
	head, err := readOptimizerFile(s.root, optimizerRunHead)
	if err != nil || researchstore.Hash(head) != s.startHash {
		return optimizerRunCommit{}, fmt.Errorf("optimizer run head changed during calculation")
	}
	startRaw, err := readOptimizerFile(s.root, optimizerRunFile(s.id, "start.json"))
	if err != nil || !bytes.Equal(startRaw, head) || decodeOptimizerRun(startRaw, &start) != nil {
		return optimizerRunCommit{}, fmt.Errorf("optimizer run start record changed during calculation")
	}
	if !optimizerRunMatchesStart(start, st) {
		return optimizerRunCommit{}, fmt.Errorf("optimizer report does not match the started run")
	}
	report, err := json.Marshal(st)
	if err != nil {
		return optimizerRunCommit{}, err
	}
	raw, err := json.Marshal(optimizerRunResult{optimizerRunVersion, s.startHash, researchstore.Hash(report), report})
	if err != nil || len(raw) > researchstore.ObjectMaxBytes {
		return optimizerRunCommit{}, fmt.Errorf("invalid or oversized optimizer report")
	}
	if err := writeNewOptimizerRunFile(s.root, optimizerRunFile(s.id, "report.json"), raw); err != nil {
		return optimizerRunCommit{}, err
	}
	return optimizerRunCommit{optimizerRunVersion, s.startHash, researchstore.Hash(raw)}, nil
}

func optimizerRunMatchesStart(start optimizerRunStart, st optState) bool {
	if st.RunID != start.ID || st.RetryOf != start.RetryOf || st.Days != start.Days || st.Running || st.ExternalRun || st.Interrupted || st.Configuration == nil {
		return false
	}
	if !reflect.DeepEqual(start.Source, st.Source) || !reflect.DeepEqual(start.SandboxLimits, st.SandboxLimits) || st.StartSource != nil || st.StartError != "" {
		return false
	}
	expected := cloneOptimizerCfg(start.Configuration)
	actual := cloneOptimizerCfg(*st.Configuration)
	if st.ResearchBudget != nil && st.ResearchBudget.RandomSeed != actual.RandomSeed {
		return false
	}
	if actual.RandomSeed != expected.RandomSeed {
		if expected.RandomSeed != "" || st.ResearchBudget == nil || st.ResearchBudget.SeedSource != "clock" ||
			validateOptCfg(actual) != nil {
			return false
		}
		expected.RandomSeed = actual.RandomSeed
	}
	return reflect.DeepEqual(expected, actual)
}

func decodeOptimizerRun(raw []byte, v any) error {
	if err := strictjson.Check(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func parseOptimizerRunStart(raw []byte, id string) (optimizerRunStart, error) {
	var start optimizerRunStart
	if decodeOptimizerRun(raw, &start) != nil || start.Version != optimizerRunLegacyVersion && start.Version != optimizerRunVersion ||
		start.ID != id || start.StartedAt.IsZero() || validateOptCfg(start.Configuration) != nil || !start.SandboxLimits.valid() ||
		start.RetryOf != "" && (!validOptimizerRunID(start.RetryOf) || start.RetryOf == start.ID) {
		return optimizerRunStart{}, fmt.Errorf("optimizer run start record is missing or changed")
	}
	return start, nil
}

type optimizerRunHistoryRow struct {
	ID        string    `json:"runId"`
	StartedAt time.Time `json:"startedAt"`
	Days      int       `json:"days"`
}

type optimizerRunHistory struct {
	Runs       []optimizerRunHistoryRow `json:"runs"`
	NextBefore string                   `json:"nextBefore,omitempty"`
}

// Listing uses only start records. Opening an item still verifies the matching
// commit and report; the list itself never certifies a result as finished.
func readOptimizerRunHistory(ctx context.Context, root, before string) (optimizerRunHistory, error) {
	history := optimizerRunHistory{Runs: []optimizerRunHistoryRow{}}
	dir, err := optimizerPath(root, "opt-runs")
	if err != nil {
		return history, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) && before == "" {
		return history, nil
	}
	if err != nil {
		return history, err
	}
	read := func(id string) (optimizerRunHistoryRow, error) {
		raw, err := researchstore.ReadFile(filepath.Join(dir, id, "start.json"), 1<<20)
		if err != nil {
			return optimizerRunHistoryRow{}, err
		}
		start, err := parseOptimizerRunStart(raw, id)
		return optimizerRunHistoryRow{start.ID, start.StartedAt, start.Days}, err
	}
	newer := func(a, b optimizerRunHistoryRow) bool {
		if a.StartedAt.Equal(b.StartedAt) {
			return a.ID > b.ID
		}
		return a.StartedAt.After(b.StartedAt)
	}
	var cursor optimizerRunHistoryRow
	if before != "" {
		if !validOptimizerRunID(before) {
			return history, fmt.Errorf("invalid optimizer history cursor")
		}
		cursor, err = read(before)
		if err != nil {
			return history, err
		}
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return history, err
		}
		if !entry.IsDir() || !validOptimizerRunID(entry.Name()) {
			continue
		}
		row, err := read(entry.Name())
		if err == nil && (before == "" || newer(cursor, row)) {
			history.Runs = append(history.Runs, row)
		}
	}
	sort.Slice(history.Runs, func(i, j int) bool { return newer(history.Runs[i], history.Runs[j]) })
	const pageSize = 20
	if len(history.Runs) > pageSize {
		history.Runs = history.Runs[:pageSize]
		history.NextBefore = history.Runs[pageSize-1].ID
	}
	return history, nil
}

func readOptimizerRunHead(root string) ([]byte, string, error) {
	head, err := readOptimizerFile(root, optimizerRunHead)
	if err != nil || head == nil {
		return nil, "", err
	}
	var current optimizerRunStart
	if decodeOptimizerRun(head, &current) != nil || !validOptimizerRunID(current.ID) {
		return nil, "", fmt.Errorf("%w: invalid optimizer run head", errOptimizerRecoveryEvidenceInvalid)
	}
	return head, current.ID, nil
}

// Callers saving a proposal hold the writer lock while inspecting this view.
// A start without a terminal artifact cannot fall back to an older report.
func readStoredOptimizerRun(root, id string) (*optState, error) {
	var head []byte
	if id == "" {
		var err error
		head, id, err = readOptimizerRunHead(root)
		if err != nil {
			return nil, err
		}
		if head == nil {
			return readLegacyOptReport(root)
		}
	}
	if !validOptimizerRunID(id) {
		return nil, fmt.Errorf("invalid optimizer run ID")
	}
	startRaw, err := readOptimizerFile(root, optimizerRunFile(id, "start.json"))
	if err != nil {
		return nil, err
	}
	if head == nil && startRaw == nil {
		return nil, os.ErrNotExist
	}
	start, err := parseOptimizerRunStart(startRaw, id)
	if err != nil || head != nil && !bytes.Equal(head, startRaw) {
		return nil, fmt.Errorf("optimizer run start record is missing or changed")
	}
	startHash := researchstore.Hash(startRaw)
	var commit optimizerRunCommit
	if start.Version == optimizerRunVersion {
		raw, err := readOptimizerFile(root, optimizerRunFile(id, "commit.json"))
		if err != nil {
			return nil, err
		}
		if raw == nil {
			return interruptedOptimizerRun(start), nil
		}
		if decodeOptimizerRun(raw, &commit) != nil || commit.Version != start.Version || commit.StartSHA256 != startHash {
			return nil, fmt.Errorf("optimizer report commit differs from its run")
		}
	}
	terminal, err := readOptimizerFile(root, optimizerRunFile(id, "report.json"))
	if err != nil {
		return nil, err
	}
	if terminal == nil && start.Version == optimizerRunLegacyVersion {
		return interruptedOptimizerRun(start), nil
	}
	if start.Version == optimizerRunVersion && (terminal == nil || commit.ArtifactSHA256 != researchstore.Hash(terminal)) {
		return nil, fmt.Errorf("optimizer report differs from its run or checksum")
	}
	return parseOptimizerRunReport(start, startHash, terminal)
}

func parseOptimizerRunReport(start optimizerRunStart, startHash string, terminal []byte) (*optState, error) {
	var receipt optimizerRunResult
	var st optState
	if decodeOptimizerRun(terminal, &receipt) != nil || receipt.Version != start.Version ||
		receipt.StartSHA256 != startHash || receipt.ReportSHA256 != researchstore.Hash(receipt.Report) ||
		json.Unmarshal(receipt.Report, &st) != nil || st.RunID != start.ID || st.Running || st.Interrupted ||
		start.Version == optimizerRunVersion && !optimizerRunMatchesStart(start, st) {
		return nil, fmt.Errorf("optimizer report differs from its run or checksum")
	}
	st.ReportSHA256 = receipt.ReportSHA256
	return &st, nil
}

func interruptedOptimizerRun(start optimizerRunStart) *optState {
	return &optState{RunID: start.ID, RetryOf: start.RetryOf, Days: start.Days, Configuration: &start.Configuration, Source: start.Source, SandboxLimits: start.SandboxLimits, Phase: "прервано", Interrupted: true,
		Error: "Пересчёт прервался до публикации отчёта."}
}

func readOptReport(root string) (*optState, error) {
	return readOptimizerRunStatus(root, "")
}

func readOptimizerRunStatus(root, id string) (*optState, error) {
	st, err := readStoredOptimizerRun(root, id)
	if err != nil || st == nil || !st.Interrupted {
		return st, err
	}
	lock, err := lockOptimizerRuns(root, false)
	switch {
	case errors.Is(err, errOptimizerRunBusy):
		current, err := readStoredOptimizerRun(root, "")
		if err != nil {
			return nil, err
		}
		if id == "" || current != nil && current.RunID == id {
			st = current
			if st != nil && st.Interrupted {
				st.Running, st.ExternalRun, st.Interrupted = true, true, false
				st.Phase, st.Error = "пересчёт в другом процессе", ""
			}
		}
	case err == nil:
		defer lock.Close()
		return readStoredOptimizerRun(root, id)
	case !os.IsNotExist(err):
		return nil, err
	}
	return st, nil
}
