package proactive

// Registry history is an observation of legacy rows, never a risk budget,
// unique-trade ledger, training dataset or strategy admission.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const registryMaxBytes = 8 << 20
const registryMaxRows = 65536

type RegistryOutcome struct {
	Date   string  `json:"date"`
	Ticker string  `json:"ticker"`
	Branch string  `json:"branch"`
	Kind   string  `json:"kind"`
	Dir    int     `json:"dir"`
	PnL    float64 `json:"pnl"`
}
type RegistryGroup struct {
	Ticker   string  `json:"ticker"`
	Kind     string  `json:"kind"`
	Dir      int     `json:"dir"`
	Rows     int     `json:"rows"`
	PnL      float64 `json:"pnl"`
	LastDate string  `json:"lastDate"`
}
type RegistryHistory struct {
	Schema                  string                `json:"schema"`
	Status                  string                `json:"status"`
	Reason                  string                `json:"reason,omitempty"`
	ReadOnly                bool                  `json:"readOnly"`
	Available               bool                  `json:"available"`
	SourceSHA256            *string               `json:"sourceSHA256"`
	SourceBytes             *int                  `json:"sourceBytes"`
	Rows                    *int                  `json:"rows"`
	PnL                     *float64              `json:"pnl"`
	IdenticalValueRows      *int                  `json:"identicalValueRows"`
	Groups                  []RegistryGroup       `json:"groups"`
	Recent                  []RegistryOutcome     `json:"recent"`
	UniqueTradeIDsAvailable bool                  `json:"uniqueTradeIDsAvailable"`
	BrokerReconciled        bool                  `json:"brokerReconciled"`
	TrainingEligible        bool                  `json:"trainingEligible"`
	ExecutionAuthorized     bool                  `json:"executionAuthorized"`
	ValidatedOOS            bool                  `json:"validatedOOS"`
	LiveApproved            bool                  `json:"liveApproved"`
	Writer                  *RegistryWriterStatus `json:"writer,omitempty"`
}

func unknownRegistry(status, reason string) RegistryHistory {
	return RegistryHistory{Schema: "proactive-registry-observation-v1", Status: status, Reason: reason, ReadOnly: true, Groups: []RegistryGroup{}, Recent: []RegistryOutcome{}}
}

// Check ancestors top down, before inspecting children of a symlink.
// allowMissing is used before creating a directory or an exclusive marker.
func inspectRegistryPath(path string, allowMissing bool) (string, os.FileInfo, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, fmt.Errorf("SOURCE_UNAVAILABLE")
	}
	// Reject lexical restricted paths before filesystem inspection.
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") {
			return "", nil, fmt.Errorf("RESTRICTED_SOURCE")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	for _, name := range []string{"Library/Keychains", "Library/Cookies", "Library/Safari", "Library/Messages", "Library/Mail", "Library/Preferences/jetbrains", "Library/Caches/JetBrains", "Library/Logs/JetBrains", "Library/Application Support/Google/Chrome", "Library/Application Support/Firefox", "Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge", "Library/Application Support/Code", "Library/Application Support/JetBrains"} {
		if strings.Contains(filepath.ToSlash(abs), "/"+name) {
			return "", nil, fmt.Errorf("RESTRICTED_SOURCE")
		}
	}
	var ancestors []string
	for p := abs; ; p = filepath.Dir(p) {
		ancestors = append(ancestors, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		p := ancestors[i]
		info, e := os.Lstat(p)
		if e != nil {
			if allowMissing && os.IsNotExist(e) {
				return abs, nil, nil
			}
			return "", nil, e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("SYMLINK_SOURCE")
		}
		if p == abs {
			return abs, info, nil
		}
		if !info.IsDir() {
			return "", nil, fmt.Errorf("SOURCE_PARENT_NOT_DIRECTORY")
		}
	}
	return "", nil, fmt.Errorf("SOURCE_UNAVAILABLE")
}

func registryBytes(path string) ([]byte, error) {
	abs, before, err := inspectRegistryPath(path, false)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > registryMaxBytes {
		return nil, fmt.Errorf("SOURCE_SIZE_OR_TYPE")
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) || !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("SOURCE_CHANGED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, registryMaxBytes+1))
	if err != nil || len(raw) > registryMaxBytes {
		return nil, fmt.Errorf("SOURCE_READ_FAILED")
	}
	after, e := f.Stat()
	final, e2 := os.Lstat(abs)
	if e != nil || e2 != nil || !os.SameFile(before, after) || !os.SameFile(before, final) || before.Size() != after.Size() || before.Size() != final.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(final.ModTime()) {
		return nil, fmt.Errorf("SOURCE_CHANGED")
	}
	return raw, nil
}

var registryTicker = regexp.MustCompile(`^[A-Z][A-Z0-9._-]{0,23}$`)
var registryKind = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
var registryNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,15})(\.[0-9]{1,18})?([eE][+-]?[0-9]{1,3})?$`)

// ReadRegistryHistory keeps duplicate-valued rows: without a trade ID neither
// deduplicating them nor declaring them independent executions is justified.
func ReadRegistryHistory(path string, at time.Time) (RegistryHistory, error) {
	if path == "" {
		return unknownRegistry("DISABLED", "NO_PERSISTENT_REGISTRY"), nil
	}
	if _, info, err := inspectRegistryPath(path+".pending", true); err != nil || info != nil {
		return unknownRegistry("REVIEW_REQUIRED", "APPEND_PENDING_OR_UNSAFE"), fmt.Errorf("proactive registry: APPEND_PENDING_OR_UNSAFE")
	}
	raw, err := registryBytes(path)
	if err != nil {
		status, reason := "REVIEW_REQUIRED", "SOURCE_UNAVAILABLE_OR_UNSAFE"
		if os.IsNotExist(err) {
			status, reason = "MISSING", "NO_CAPTURED_REGISTRY"
		}
		return unknownRegistry(status, reason), fmt.Errorf("proactive registry: %s", reason)
	}
	if _, info, err := inspectRegistryPath(path+".pending", true); err != nil || info != nil {
		return unknownRegistry("REVIEW_REQUIRED", "APPEND_PENDING_OR_UNSAFE"), fmt.Errorf("proactive registry: APPEND_PENDING_OR_UNSAFE")
	}
	return decodeRegistryHistory(raw, at)
}

func decodeRegistryHistory(raw []byte, at time.Time) (RegistryHistory, error) {
	fail := func(reason string) (RegistryHistory, error) {
		return unknownRegistry("REVIEW_REQUIRED", reason), fmt.Errorf("proactive registry: %s", reason)
	}
	if len(raw) > registryMaxBytes {
		return fail("SOURCE_SIZE_OR_TYPE")
	}
	if at.IsZero() {
		return fail("CLOCK_UNAVAILABLE")
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return fail("INCOMPLETE_LAST_ROW")
	}
	limit := big.NewRat(1_000_000_000_000_000, 1)
	total := new(big.Rat)
	sums := map[string]*big.Rat{}
	groups := map[string]*RegistryGroup{}
	seen := map[string]bool{}
	duplicates, rows := 0, 0
	recent := []RegistryOutcome{}
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if len(line) > 4096 || strictjson.Check(line) != nil {
			return fail("MALFORMED_ROW")
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(line, &fields) != nil || len(fields) != 6 {
			return fail("ROW_SCHEMA_DIFFERS")
		}
		for _, name := range []string{"date", "ticker", "branch", "kind", "dir", "pnl"} {
			if len(fields[name]) == 0 || bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
				return fail("MISSING_ROW_FIELD")
			}
		}
		var value RegistryOutcome
		if json.Unmarshal(line, &value) != nil || !validRuntimeDate(value.Date) || value.Date > at.In(msk).Format("2006-01-02") || !registryTicker.MatchString(value.Ticker) || !registryKind.MatchString(value.Kind) || value.Branch == "" || len(value.Branch) > 256 || strings.ContainsAny(value.Branch, "\r\n\t") || value.Dir < -1 || value.Dir > 1 {
			return fail("INVALID_ROW_VALUE")
		}
		number := string(fields["pnl"])
		if !registryNumber.MatchString(number) {
			return fail("INVALID_PNL_NUMBER")
		}
		amount, ok := new(big.Rat).SetString(number)
		if !ok || new(big.Rat).Abs(amount).Cmp(limit) > 0 {
			return fail("PNL_OUT_OF_RANGE")
		}
		total.Add(total, amount)
		if new(big.Rat).Abs(total).Cmp(limit) > 0 {
			return fail("TOTAL_OUT_OF_RANGE")
		}
		rows++
		if rows > registryMaxRows {
			return fail("ROW_BUDGET_EXCEEDED")
		}
		key := fmt.Sprintf("%s|%s|%d", value.Ticker, value.Kind, value.Dir)
		if groups[key] == nil {
			groups[key] = &RegistryGroup{Ticker: value.Ticker, Kind: value.Kind, Dir: value.Dir}
			sums[key] = new(big.Rat)
			if len(groups) > 1024 {
				return fail("GROUP_BUDGET_EXCEEDED")
			}
		}
		g := groups[key]
		g.Rows++
		sums[key].Add(sums[key], amount)
		if new(big.Rat).Abs(sums[key]).Cmp(limit) > 0 {
			return fail("GROUP_PNL_OUT_OF_RANGE")
		}
		if value.Date > g.LastDate {
			g.LastDate = value.Date
		}
		canonical, _ := json.Marshal([]any{value.Date, value.Ticker, value.Branch, value.Kind, value.Dir, amount.RatString()})
		identity := string(canonical)
		if seen[identity] {
			duplicates++
		}
		seen[identity] = true
		recent = append(recent, value)
		if len(recent) > 30 {
			recent = recent[1:]
		}
	}
	view := unknownRegistry("RECORDED_UNVERIFIED", "")
	for key, g := range groups {
		g.PnL, _ = sums[key].Float64()
		view.Groups = append(view.Groups, *g)
	}
	sort.Slice(view.Groups, func(i, j int) bool {
		a, b := view.Groups[i], view.Groups[j]
		if a.Ticker != b.Ticker {
			return a.Ticker < b.Ticker
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Dir < b.Dir
	})
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	size := len(raw)
	pnl, _ := total.Float64()
	view.Available = true
	view.SourceSHA256 = &digest
	view.SourceBytes = &size
	view.Rows = &rows
	view.PnL = &pnl
	view.IdenticalValueRows = &duplicates
	view.Recent = recent
	return view, nil
}

func (c *Controller) RegistryHistory() (RegistryHistory, error) {
	c.registry.mu.Lock()
	defer c.registry.mu.Unlock()
	state := c.registry.status(c.regPath)
	if state.Status == "REVIEW_REQUIRED" {
		h := unknownRegistry("REVIEW_REQUIRED", state.Reason)
		h.Writer = &state
		return h, fmt.Errorf("proactive registry: %s", state.Reason)
	}
	h, err := ReadRegistryHistory(c.regPath, time.Now())
	h.Writer = &state
	return h, err
}
