package risk

// Atomic observations of actual native calls. Replay has no global state,
// configuration setters, file readers, broker, clock reads or trading authority.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

const UpdateObservationSchema = "risk-equity-update-v1"
const EntryObservationSchema = "risk-can-enter-v1"

type UpdateObservation struct {
	Schema string    `json:"schema"`
	At     time.Time `json:"at"`
	Config Config    `json:"config"`
	Before State     `json:"before"`
	Equity float64   `json:"equity"`
	After  State     `json:"after"`
	Issue  string    `json:"issue,omitempty"`
}

type EntryObservation struct {
	Schema       string      `json:"schema"`
	At           time.Time   `json:"at"`
	Config       Config      `json:"config"`
	State        State       `json:"state"`
	Result       EntryResult `json:"result"`
	Issue        string      `json:"issue,omitempty"`
	ReviewedOpen bool        `json:"reviewedOpen,omitempty"`
}

func ownObservedConfig(cfg Config) (Config, string) {
	if len(cfg.Blackouts) > 4096 {
		cfg.Blackouts = nil
		return cfg, "risk_config_over_budget"
	}
	for _, date := range cfg.Blackouts {
		if len(date) > 128 {
			cfg.Blackouts = nil
			return cfg, "risk_config_over_budget"
		}
	}
	cfg.Blackouts = append([]string(nil), cfg.Blackouts...)
	return cfg, ""
}

func (e *Engine) UpdateObserved(equity float64, at time.Time) (State, UpdateObservation) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg, issue := ownObservedConfig(e.cfg)
	observation := UpdateObservation{Schema: UpdateObservationSchema, At: at, Config: cfg, Before: e.st, Equity: equity, Issue: issue}
	state := e.updateLocked(equity, at)
	observation.After = state
	return state, observation
}

func (e *Engine) CanEnterObserved(at time.Time) (EntryResult, EntryObservation) {
	return e.CanEnterObservedWithSession(at, false)
}

func (e *Engine) CanEnterObservedWithSession(at time.Time, reviewedOpen bool) (EntryResult, EntryObservation) {
	e.mu.Lock()
	cfg, issue := ownObservedConfig(e.cfg)
	state := e.st
	// Use the original config even when observation exceeded its own budget.
	result, _ := canEnterInSession(e.cfg, state, at, reviewedOpen)
	e.mu.Unlock()
	return result, EntryObservation{Schema: EntryObservationSchema, At: at, Config: cfg, State: state, Result: result, Issue: issue, ReviewedOpen: reviewedOpen}
}

// Time zone names and monotonic clock metadata are not serialized state.
func EqualObservedState(a, b State) bool {
	x, ex := json.Marshal(a)
	y, ey := json.Marshal(b)
	return ex == nil && ey == nil && bytes.Equal(x, y)
}

func VerifyUpdateObservation(observation UpdateObservation) error {
	_, issue := ownObservedConfig(observation.Config)
	if observation.Schema != UpdateObservationSchema || observation.At.IsZero() || observation.Issue != "" || issue != "" {
		return fmt.Errorf("risk update observation unavailable")
	}
	engine := New(observation.Config)
	// Restore the EXACT pre-call state, without normalization by recovery code.
	engine.st = observation.Before
	state := engine.Update(observation.Equity, observation.At)
	if !EqualObservedState(state, observation.After) {
		return fmt.Errorf("risk update differs from native replay")
	}
	return nil
}

func VerifyEntryObservation(observation EntryObservation) error {
	_, issue := ownObservedConfig(observation.Config)
	if observation.Schema != EntryObservationSchema || observation.At.IsZero() || observation.Issue != "" || issue != "" {
		return fmt.Errorf("risk entry observation unavailable")
	}
	result, _ := canEnterInSession(observation.Config, observation.State, observation.At, observation.ReviewedOpen)
	if result != observation.Result {
		return fmt.Errorf("risk entry result differs from native replay")
	}
	return nil
}
