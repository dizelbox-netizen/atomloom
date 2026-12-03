package proactive

// Immutable consumer state for replay. Restored controllers are isolated:
// registry paths and file I/O are never restored from research artifacts.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"
	"tradertip/internal/strictjson"
)

const RuntimeSchema = "proactive-runtime-state-v2"
const RuntimeRulesSchema = "proactive-runtime-rules-v2"
const RuntimeMaxBytes = 16 << 20

var ErrRuntimeBusy = errors.New("proactive runtime busy")

func runtimeHash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func runtimeFinite(v float64) bool  { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func validRuntimeDate(date string) bool {
	v, e := time.Parse("2006-01-02", date)
	return e == nil && v.Format("2006-01-02") == date
}
func validRuntimeAggregate(a DayAgg) bool {
	for _, v := range []float64{a.High, a.Low, a.VWAP, a.ATR, a.MedianVol, a.Close} {
		if !runtimeFinite(v) || v < 0 {
			return false
		}
	}
	if a.Low <= 0 || a.High < a.Low {
		return false
	}
	for _, v := range a.Nodes {
		if !runtimeFinite(v) || v <= 0 {
			return false
		}
	}
	return true
}
func validRuntimeConfig(c Cfg) bool {
	v := reflect.ValueOf(c)
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Kind() == reflect.Float64 && !runtimeFinite(v.Field(i).Float()) {
			return false
		}
	}
	for _, m := range []float64{c.SoftSizeMul, c.BreakoutSizeMul, c.AIAgainstMul, c.NarrowSizeMul} {
		if m < 0 || m > 1 {
			return false
		}
	}
	for _, w := range c.Forbidden {
		if w.From < 0 || w.To <= w.From || w.To > 1440 {
			return false
		}
	}
	return c.MaxTradesPerDay >= 0 && c.VolMult >= 0 && c.MaxDistATR >= 0 && c.PullMinATR >= 0
}

// Only these two documented plan-selection refusals permit the existing
// externally configured reduced-size fallback. Unknown failures stay hard.
func StructuralRejection(reason string) bool {
	return reason != "бумага вне плана дня" && reason != "ветка: ничего не делать (сигнал вне уровней плана)"
}
func cloneRuntimeBranch(b *Branch) *Branch {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}
func (c *Controller) ownedBranchLocked(ticker, id string) *Branch {
	if p := c.plans[ticker]; p != nil {
		for _, b := range p.Branches {
			if b != nil && b.ID == id {
				return b
			}
		}
	}
	return nil
}
func (c *Controller) runtimeEntryIssueLocked(ticker, date string, at time.Time, price float64, dir int, ai float64) string {
	if !validRuntimeDate(date) || at.IsZero() || at.In(msk).Format("2006-01-02") != date || dir != 1 && dir != -1 || !runtimeFinite(price) || price <= 0 || !runtimeFinite(ai) || !validRuntimeConfig(c.cfg) {
		return "данные плана не подтверждены"
	}
	if c.curDate != "" && c.curDate != date {
		return "план другой торговой сессии"
	}
	if issue := c.issues[ticker]; issue != "" {
		return issue
	}
	for _, b := range c.recent[ticker] {
		if b.t.After(at) {
			return "данные плана доступны позже сигнала"
		}
	}
	return ""
}

type RuntimeBar struct {
	At     time.Time `json:"at"`
	Close  float64   `json:"close"`
	Volume float64   `json:"volume"`
}
type RuntimePlan struct {
	Date         string            `json:"date"`
	PreviousDate string            `json:"previousDate"`
	Ticker       string            `json:"ticker"`
	Mode         string            `json:"mode"`
	Priority     float64           `json:"priority"`
	Levels       []Level           `json:"levels"`
	Branches     []*BranchSnapshot `json:"branches"`
	Aggregate    DayAgg            `json:"aggregate"`
}
type RuntimeState struct {
	Date              string                  `json:"date"`
	Plans             map[string]*RuntimePlan `json:"plans"`
	Recent            map[string][]RuntimeBar `json:"recent"`
	DayTrades         int                     `json:"dayTrades"`
	DayPnL            float64                 `json:"dayPnL"`
	BudgetUnknown     bool                    `json:"budgetUnknown"`
	DayEquity         float64                 `json:"dayEquity"`
	PreviousDayPnL    float64                 `json:"previousDayPnL"`
	LossLimitFraction float64                 `json:"lossLimitFraction"`
	Priority          map[string]float64      `json:"priority"`
	Stats             RuntimeStatistics       `json:"stats"`
	Rejects           []RejectEvent           `json:"rejects"`
	NoPrevious        int                     `json:"noPrevious"`
	Issues            map[string]string       `json:"issues"`
}

// The conversion to/from Stats is a compile-time contract, including counters
// whose ordinary report JSON deliberately omits them.
type RuntimeStatistics struct {
	DayPnL         float64
	Approved       int
	ApprovedPL     float64
	ApprovedSoft   int
	FullN, SoftN   int
	FullPL, SoftPL float64
	MCRun          int
	MCRejected     int
	MCPStopSum     float64
	Rejected       int
	RejectedPL     float64
	RejectedWins   int
	Reasons        map[string]int
	BranchFires    map[string]int
}
type runtimeDocument struct {
	Schema string       `json:"schema"`
	Scope  string       `json:"scope"`
	Policy string       `json:"policy"`
	Config Cfg          `json:"config"`
	State  RuntimeState `json:"state"`
}
type runtimeRulesDocument struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Policy string `json:"policy"`
	Config Cfg    `json:"config"`
}

const runtimePolicy = "mandatory-guards-before-plan;causal-session-feed;owned-branches-v1;execution-budget-v1"

type RuntimeSnapshot struct {
	raw, id string
	doc     runtimeDocument
}
type RuntimeRules struct{ raw, id string }

// Names are explicit: a new private controller field must be classified before
// claiming that replay covers the entire controller state.
func CheckRuntimeContract() error {
	names := map[string]bool{}
	// registry holds an I/O mutex and process-local persistence diagnostics.
	// Like regPath, it has no strategy/risk authority and is not replay state.
	for _, n := range []string{"cfg", "mu", "plans", "recent", "curDate", "dayTrades", "dayPnL", "dayEquity", "prevDayPnL", "lossLimitFrac", "budgetUnknown", "priority", "stats", "rejects", "regPath", "noPrev", "issues", "registry"} {
		names[n] = true
	}
	t := reflect.TypeOf(Controller{})
	if t.NumField() != len(names) {
		return fmt.Errorf("proactive runtime source contract incomplete")
	}
	for i := 0; i < t.NumField(); i++ {
		if !names[t.Field(i).Name] {
			return fmt.Errorf("unclassified proactive runtime source field")
		}
	}
	return nil
}
func (c *Controller) captureRuntimeLocked() runtimeDocument {
	d := runtimeDocument{Schema: RuntimeSchema, Scope: "controller_state", Policy: runtimePolicy, Config: c.cfg.Clone()}
	d.Config.RegistryPath = ""
	s := RuntimeState{Date: c.curDate, DayTrades: c.dayTrades, DayPnL: c.dayPnL, DayEquity: c.dayEquity, PreviousDayPnL: c.prevDayPnL, LossLimitFraction: c.lossLimitFrac, NoPrevious: c.noPrev, Stats: RuntimeStatistics(c.stats), Rejects: append([]RejectEvent(nil), c.rejects...), Plans: map[string]*RuntimePlan{}, Recent: map[string][]RuntimeBar{}, Priority: map[string]float64{}, Issues: map[string]string{}}
	s.BudgetUnknown = c.budgetUnknown
	s.Stats.Reasons = map[string]int{}
	s.Stats.BranchFires = map[string]int{}
	for k, v := range c.stats.Reasons {
		s.Stats.Reasons[k] = v
	}
	for k, v := range c.stats.BranchFires {
		s.Stats.BranchFires[k] = v
	}
	for k, v := range c.priority {
		s.Priority[k] = v
	}
	for k, v := range c.issues {
		s.Issues[k] = v
	}
	for k, bars := range c.recent {
		copy := make([]RuntimeBar, len(bars))
		for i, b := range bars {
			copy[i] = RuntimeBar{b.t.UTC().Round(0), b.c, b.v}
		}
		s.Recent[k] = copy
	}
	for k, p := range c.plans {
		if p == nil {
			s.Plans[k] = nil
			continue
		}
		a := p.DayAgg
		a.Nodes = append([]float64(nil), a.Nodes...)
		plan := &RuntimePlan{Date: p.Date, PreviousDate: p.PreviousDate, Ticker: p.Ticker, Mode: p.Mode, Priority: p.Priority, Levels: append([]Level(nil), p.Levels...), Aggregate: a}
		for _, b := range p.Branches {
			plan.Branches = append(plan.Branches, SnapshotBranch(b))
		}
		s.Plans[k] = plan
	}
	d.State = s
	return d
}
func (c *Controller) TrySnapshotRuntime() (*RuntimeSnapshot, error) {
	if c == nil {
		return nil, fmt.Errorf("proactive controller absent")
	}
	if e := CheckRuntimeContract(); e != nil {
		return nil, e
	}
	if !c.mu.TryLock() {
		return nil, ErrRuntimeBusy
	}
	if len(c.plans) > 8192 || len(c.recent) > 8192 || len(c.priority) > 8192 || len(c.issues) > 8192 || len(c.rejects) > 262144 {
		c.mu.Unlock()
		return nil, fmt.Errorf("proactive runtime collection budget exceeded")
	}
	d := c.captureRuntimeLocked()
	c.mu.Unlock()
	return captureRuntimeDocument(d)
}
func captureRuntimeDocument(d runtimeDocument) (*RuntimeSnapshot, error) {
	if d.Schema != RuntimeSchema || d.Scope != "controller_state" || d.Policy != runtimePolicy || d.Config.RegistryPath != "" || !validRuntimeConfig(d.Config) {
		return nil, fmt.Errorf("proactive runtime policy invalid")
	}
	s := d.State
	if s.Plans == nil || s.Recent == nil || s.Priority == nil || s.Issues == nil || s.Stats.Reasons == nil || s.Stats.BranchFires == nil {
		return nil, fmt.Errorf("proactive runtime maps required")
	}
	if s.Date != "" && !validRuntimeDate(s.Date) || len(s.Plans) > 8192 || len(s.Recent) > 8192 || len(s.Priority) > 8192 || len(s.Issues) > 8192 || len(s.Rejects) > 262144 {
		return nil, fmt.Errorf("proactive runtime state invalid or oversized")
	}
	for ticker, bars := range s.Recent {
		if ticker == "" || len(bars) > 32 {
			return nil, fmt.Errorf("proactive runtime bars invalid")
		}
		var last time.Time
		for _, b := range bars {
			if b.At.IsZero() || !last.IsZero() && !b.At.After(last) || !runtimeFinite(b.Close) || b.Close <= 0 || !runtimeFinite(b.Volume) || b.Volume < 0 {
				return nil, fmt.Errorf("proactive runtime bars invalid")
			}
			last = b.At
		}
	}
	for ticker, p := range s.Plans {
		if p == nil {
			continue
		}
		if ticker != p.Ticker || !validRuntimeDate(p.Date) || p.PreviousDate != "" && (!validRuntimeDate(p.PreviousDate) || p.PreviousDate >= p.Date) || len(p.Branches) > 8192 {
			return nil, fmt.Errorf("proactive runtime plan invalid")
		}
	}
	raw, e := json.Marshal(d)
	if e != nil || len(raw) > RuntimeMaxBytes {
		return nil, fmt.Errorf("proactive runtime encoding or budget")
	}
	var owned runtimeDocument
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("proactive runtime invalid")
	}
	return &RuntimeSnapshot{string(raw), runtimeHash(raw), owned}, nil
}
func ParseRuntime(raw []byte) (*RuntimeSnapshot, error) {
	if len(raw) == 0 || len(raw) > RuntimeMaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("proactive runtime JSON invalid")
	}
	var d runtimeDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil {
		return nil, fmt.Errorf("proactive runtime document invalid")
	}
	s, e := captureRuntimeDocument(d)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(s.Artifact(), raw) {
		return nil, fmt.Errorf("proactive runtime noncanonical or incomplete")
	}
	return s, nil
}
func (s *RuntimeSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *RuntimeSnapshot) ID() string {
	if s == nil {
		return ""
	}
	return s.id
}
func (s *RuntimeSnapshot) Config() Cfg {
	if s == nil {
		return Cfg{}
	}
	return s.doc.Config.Clone()
}
func (s *RuntimeSnapshot) Rules() *RuntimeRules {
	if s == nil {
		return nil
	}
	raw, _ := json.Marshal(runtimeRulesDocument{RuntimeRulesSchema, "immutable_controller_rules", runtimePolicy, s.doc.Config})
	return &RuntimeRules{string(raw), runtimeHash(raw)}
}
func (r *RuntimeRules) Artifact() []byte {
	if r == nil {
		return nil
	}
	return []byte(r.raw)
}
func (r *RuntimeRules) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
func (r *RuntimeRules) Config() Cfg {
	if r == nil {
		return Cfg{}
	}
	var d runtimeRulesDocument
	_ = json.Unmarshal(r.Artifact(), &d)
	return d.Config.Clone()
}
func ParseRuntimeRules(raw []byte) (*RuntimeRules, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("proactive rules invalid")
	}
	var d runtimeRulesDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != RuntimeRulesSchema || d.Scope != "immutable_controller_rules" || d.Policy != runtimePolicy || d.Config.RegistryPath != "" || !validRuntimeConfig(d.Config) {
		return nil, fmt.Errorf("proactive rules contract invalid")
	}
	canonical, _ := json.Marshal(d)
	if !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("proactive rules noncanonical")
	}
	return &RuntimeRules{string(raw), runtimeHash(raw)}, nil
}
func (s *RuntimeSnapshot) Restore() (*Controller, error) {
	if s == nil {
		return nil, fmt.Errorf("proactive state absent")
	}
	d := s.doc
	var owned runtimeDocument
	if json.Unmarshal(s.Artifact(), &owned) != nil {
		return nil, fmt.Errorf("proactive state invalid")
	}
	d = owned
	c := NewIsolated(d.Config)
	v := d.State
	c.curDate = v.Date
	c.dayTrades = v.DayTrades
	c.dayPnL = v.DayPnL
	c.budgetUnknown = v.BudgetUnknown
	c.dayEquity = v.DayEquity
	c.prevDayPnL = v.PreviousDayPnL
	c.lossLimitFrac = v.LossLimitFraction
	c.priority = v.Priority
	c.stats = Stats(v.Stats)
	c.rejects = v.Rejects
	c.noPrev = v.NoPrevious
	c.issues = v.Issues
	for k, bars := range v.Recent {
		for _, b := range bars {
			c.recent[k] = append(c.recent[k], barCtx{b.At, b.Close, b.Volume})
		}
	}
	for k, p := range v.Plans {
		if p == nil {
			c.plans[k] = nil
			continue
		}
		plan := &PlanDay{Date: p.Date, PreviousDate: p.PreviousDate, Ticker: p.Ticker, Mode: p.Mode, Priority: p.Priority, Levels: p.Levels, DayAgg: p.Aggregate}
		for _, b := range p.Branches {
			plan.Branches = append(plan.Branches, b.Restore())
		}
		c.plans[k] = plan
	}
	return c, nil
}
func (s *RuntimeSnapshot) AvailableAt(at time.Time) error {
	if s == nil || at.IsZero() {
		return fmt.Errorf("explicit proactive observation required")
	}
	if s.doc.State.Date > at.In(msk).Format("2006-01-02") {
		return fmt.Errorf("proactive session after observation")
	}
	for _, p := range s.doc.State.Plans {
		if p != nil && p.Date > at.In(msk).Format("2006-01-02") {
			return fmt.Errorf("proactive plan after observation")
		}
	}
	for _, bars := range s.doc.State.Recent {
		for _, b := range bars {
			if b.At.After(at) {
				return fmt.Errorf("proactive bar after observation")
			}
		}
	}
	return nil
}
func (s *RuntimeSnapshot) HoldsAt(at time.Time) ([]string, error) {
	if e := s.AvailableAt(at); e != nil {
		return nil, e
	}
	holds := []string{"proactive_input_and_session_attestation_missing", "proactive_runtime_state_observation_unattested", "proactive_full_profile_release_binding", "proactive_post_decision_execution_unbound"}
	if s.doc.Config.MCSim != 0 {
		holds = append(holds, "proactive_post_decision_mc_unbound")
	}
	return holds, nil
}

// Match the native configuration inventory's field-name encoding. Paths are
// observation storage, not a mathematical parameter or restored capability.
func RuntimeNativeConfigArtifact(cfg Cfg) ([]byte, error) {
	cfg = cfg.Clone()
	cfg.RegistryPath = ""
	var encode func(reflect.Value) any
	encode = func(v reflect.Value) any {
		switch v.Kind() {
		case reflect.Struct:
			m := map[string]any{}
			for i := 0; i < v.NumField(); i++ {
				m[v.Type().Field(i).Name] = encode(v.Field(i))
			}
			return m
		case reflect.Slice:
			if v.IsNil() {
				return nil
			}
			a := make([]any, v.Len())
			for i := range a {
				a[i] = encode(v.Index(i))
			}
			return a
		case reflect.Bool:
			return v.Bool()
		case reflect.String:
			return v.String()
		case reflect.Int:
			return v.Int()
		case reflect.Float64:
			return v.Float()
		}
		return nil
	}
	return json.Marshal(encode(reflect.ValueOf(cfg)))
}
