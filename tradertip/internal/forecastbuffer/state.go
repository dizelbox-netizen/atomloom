// Package forecastbuffer captures and replays the advisory forecast queue.
// It has no broker, clock, file I/O, provider callbacks or execution grants.
package forecastbuffer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"time"
	"tradertip/internal/strictjson"
)

const Schema = "forecast-buffer-state-v1"
const RulesSchema = "forecast-buffer-rules-v1"
const MaxBytes = 8 << 20
const Refresh = 15 * time.Minute
const EntryWindow = 45 * time.Minute

var msk = time.FixedZone("MSK", 3*3600)

type Policy struct {
	Version                 string `json:"version"`
	RefreshNS               int64  `json:"refreshNS"`
	EntryWindowNS           int64  `json:"entryWindowNS"`
	EntryWindowEndInclusive bool   `json:"entryWindowEndInclusive"`
	ProfitOnlyScheduledExit bool   `json:"profitOnlyScheduledExit"`
	SourcePolicy            string `json:"sourcePolicy"`
	Timezone                string `json:"timezone"`
}

func BuiltinPolicy() Policy {
	return Policy{"causal-receipt-v1", int64(Refresh), int64(EntryWindow), true, true, "own-latest-or-stronger-foreign;cancel-own-only", "MSK+03:00"}
}

type Task struct {
	Ticker           string    `json:"ticker"`
	Signal           string    `json:"signal"`
	Score            float64   `json:"score"`
	EntryAt          time.Time `json:"entryAt"`
	ExitAt           time.Time `json:"exitAt"`
	Created          time.Time `json:"created"`
	AvailableAt      time.Time `json:"availableAt"`
	ValidUntil       time.Time `json:"validUntil"`
	Reason           string    `json:"reason"`
	Source           string    `json:"source"`
	AuthorityPresent bool      `json:"authorityPresent"`
	OriginID         string    `json:"originID,omitempty"`
	OriginIssue      string    `json:"originIssue,omitempty"`
}
type State struct {
	Tasks     map[string]*Task     `json:"tasks"`
	LastFeed  map[string]time.Time `json:"lastFeed"`
	LastFeed2 map[string]time.Time `json:"lastFeed2"`
	Held      map[string]int       `json:"held"`
}
type document struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Policy Policy `json:"policy"`
	State  State  `json:"state"`
}
type rulesDocument struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Policy Policy `json:"policy"`
}
type Snapshot struct {
	raw, id string
	state   State
}
type Rules struct{ raw, id string }

func Hash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }

var tickerPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,31}$`)
var originPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func Clone(s State) State {
	out := State{Tasks: map[string]*Task{}, LastFeed: map[string]time.Time{}, LastFeed2: map[string]time.Time{}, Held: map[string]int{}}
	for k, t := range s.Tasks {
		if t == nil {
			out.Tasks[k] = nil
		} else {
			copy := *t
			copy.EntryAt = copy.EntryAt.UTC().Round(0)
			copy.ExitAt = copy.ExitAt.UTC().Round(0)
			copy.Created = copy.Created.UTC().Round(0)
			copy.AvailableAt = copy.AvailableAt.UTC().Round(0)
			copy.ValidUntil = copy.ValidUntil.UTC().Round(0)
			out.Tasks[k] = &copy
		}
	}
	for k, v := range s.LastFeed {
		out.LastFeed[k] = v.UTC().Round(0)
	}
	for k, v := range s.LastFeed2 {
		out.LastFeed2[k] = v.UTC().Round(0)
	}
	for k, v := range s.Held {
		out.Held[k] = v
	}
	return out
}
func validate(s State) error {
	if len(s.Tasks) > 8192 || len(s.Held) > 8192 || len(s.LastFeed) > 8192 || len(s.LastFeed2) > 8192 {
		return fmt.Errorf("forecast_buffer_state_budget")
	}
	check := func(k string) bool { return tickerPattern.MatchString(k) }
	for k, t := range s.Tasks {
		if !check(k) || t != nil && (k != t.Ticker || len(t.Reason) > 2048) {
			return fmt.Errorf("forecast_buffer_task_invalid")
		}
		if t != nil && (t.OriginID != "" && !originPattern.MatchString(t.OriginID) || t.OriginIssue != "" && t.OriginIssue != "buffer_forecast_origin_invalid") {
			return fmt.Errorf("forecast_buffer_origin_invalid")
		}
	}
	for k := range s.Held {
		if !check(k) {
			return fmt.Errorf("forecast_buffer_position_invalid")
		}
	}
	for k := range s.LastFeed {
		if !check(k) {
			return fmt.Errorf("forecast_buffer_feed_invalid")
		}
	}
	for k := range s.LastFeed2 {
		if !check(k) {
			return fmt.Errorf("forecast_buffer_feed_invalid")
		}
	}
	return nil
}
func Capture(s State) (*Snapshot, error) {
	s = Clone(s)
	if e := validate(s); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(document{Schema, "advisory_queue_state", BuiltinPolicy(), s})
	if e != nil || len(raw) > MaxBytes {
		return nil, fmt.Errorf("forecast_buffer_encoding_or_budget")
	}
	return &Snapshot{string(raw), Hash(raw), s}, nil
}
func Parse(raw []byte) (*Snapshot, error) {
	if len(raw) == 0 || len(raw) > MaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("forecast_buffer_json_invalid")
	}
	var d document
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != Schema || d.Scope != "advisory_queue_state" || d.Policy != BuiltinPolicy() {
		return nil, fmt.Errorf("forecast_buffer_schema_or_policy_invalid")
	}
	v, e := Capture(d.State)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(v.Artifact(), raw) {
		return nil, fmt.Errorf("forecast_buffer_noncanonical_or_incomplete")
	}
	return v, nil
}
func (v *Snapshot) Artifact() []byte {
	if v == nil {
		return nil
	}
	return []byte(v.raw)
}
func (v *Snapshot) ID() string {
	if v == nil {
		return ""
	}
	return v.id
}
func (v *Snapshot) State() State {
	if v == nil {
		return Clone(State{})
	}
	return Clone(v.state)
}
func (v *Snapshot) Rules() *Rules {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(rulesDocument{RulesSchema, "immutable_queue_policy", BuiltinPolicy()})
	return &Rules{string(raw), Hash(raw)}
}
func (r *Rules) Artifact() []byte {
	if r == nil {
		return nil
	}
	return []byte(r.raw)
}
func (r *Rules) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
func ParseRules(raw []byte) (*Rules, error) {
	if len(raw) == 0 || len(raw) > 64<<10 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("forecast_buffer_rules_invalid")
	}
	var d rulesDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != RulesSchema || d.Scope != "immutable_queue_policy" || d.Policy != BuiltinPolicy() {
		return nil, fmt.Errorf("forecast_buffer_rules_invalid")
	}
	canonical, _ := json.Marshal(d)
	if !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("forecast_buffer_rules_noncanonical")
	}
	return &Rules{string(raw), Hash(raw)}, nil
}
func (v *Snapshot) AvailableAt(at time.Time) error {
	if v == nil || at.IsZero() {
		return fmt.Errorf("forecast_buffer_observation_required")
	}
	for _, t := range v.state.Tasks {
		if t != nil && (t.Created.After(at) || t.AvailableAt.After(at)) {
			return fmt.Errorf("forecast_buffer_inputs_after_observation")
		}
	}
	for _, m := range []map[string]time.Time{v.state.LastFeed, v.state.LastFeed2} {
		for _, stamp := range m {
			if stamp.After(at) {
				return fmt.Errorf("forecast_buffer_inputs_after_observation")
			}
		}
	}
	return nil
}
func (v *Snapshot) HoldsAt(at time.Time) ([]string, error) {
	if e := v.AvailableAt(at); e != nil {
		return nil, e
	}
	holds := []string{"forecast_buffer_upstream_forecast_binding_missing", "forecast_buffer_state_observation_unattested"}
	for _, t := range v.state.Tasks {
		if t != nil && t.Source == "ai2" {
			holds = append(holds, "forecast_buffer_ai2_authority_unobserved")
			break
		}
	}
	return holds, nil
}
func (v *Snapshot) Tickers() []string {
	keys := []string{}
	if v != nil {
		for k := range v.state.Tasks {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}
