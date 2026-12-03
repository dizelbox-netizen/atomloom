package trades

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// EntryBehavior records a causal research context, never a deployment grant.
// StateID binds the consumed information; ID additionally binds the observation
// and its fixed expiry. Refreshing a cache cannot extend an old decision.
type EntryBehavior struct {
	Version         int       `json:"version"`
	ID              string    `json:"id"`
	StateID         string    `json:"stateId"`
	Ticker          string    `json:"ticker"`
	MarketDay       string    `json:"marketDay"`
	PassportID      string    `json:"passportId"`
	InputsID        string    `json:"inputsId"`
	At              time.Time `json:"at"`
	ValidUntil      time.Time `json:"validUntil"`
	BarEnd          time.Time `json:"barEnd"`
	IntervalMinutes int       `json:"intervalMinutes"`
	Days            int       `json:"days"`
	GapPct          float64   `json:"gapPct"`
	Streak          int       `json:"streak"`
	DDPct           float64   `json:"drawdownPct"`
	MinScoreAdd     float64   `json:"minScoreAdd"`
	VetoLong        bool      `json:"vetoLong"`
	VetoShort       bool      `json:"vetoShort"`
	Why             string    `json:"why"`
}

func CopyEntryBehavior(b *EntryBehavior) *EntryBehavior {
	if b == nil {
		return nil
	}
	c := *b
	return &c
}

func behaviorDigest(b EntryBehavior, state bool) (string, error) {
	b.ID = ""
	if state {
		b.StateID = ""
		b.At = time.Time{}
		b.ValidUntil = time.Time{}
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

func SealEntryBehavior(b EntryBehavior) (*EntryBehavior, error) {
	b.Version = 1
	b.At, b.ValidUntil, b.BarEnd = b.At.UTC().Round(0), b.ValidUntil.UTC().Round(0), b.BarEnd.UTC().Round(0)
	var err error
	b.StateID, err = behaviorDigest(b, true)
	if err != nil {
		return nil, err
	}
	b.ID, err = behaviorDigest(b, false)
	if err != nil {
		return nil, err
	}
	if err = b.Validate(); err != nil {
		return nil, err
	}
	return CopyEntryBehavior(&b), nil
}

func (b *EntryBehavior) Validate() error {
	if b == nil || b.Version != 1 || b.Ticker == "" || b.Ticker != strings.ToUpper(strings.TrimSpace(b.Ticker)) || !validEntryHash(b.PassportID) || !validEntryHash(b.InputsID) || b.At.IsZero() || b.BarEnd.IsZero() || b.BarEnd.After(b.At) || !b.ValidUntil.After(b.At) || b.ValidUntil.After(b.At.Add(EntrySignalTTL)) || b.Days < 2 || b.Days > 21 || b.Streak < 1-b.Days || b.Streak > b.Days-1 {
		return fmt.Errorf("behavior_evidence_invalid")
	}
	switch b.IntervalMinutes {
	case 1, 2, 3, 5, 10, 15, 30, 60, 120, 240, 1440:
	default:
		return fmt.Errorf("behavior_interval_invalid")
	}
	msk := time.FixedZone("MSK", 3*3600)
	local := b.At.In(msk)
	if b.MarketDay != local.Format("2006-01-02") || b.ValidUntil.After(time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, msk)) || b.ValidUntil.After(b.BarEnd.Add(time.Duration(b.IntervalMinutes)*time.Minute+EntrySignalTTL)) {
		return fmt.Errorf("behavior_evidence_expiry_invalid")
	}
	for _, v := range []float64{b.GapPct, b.DDPct, b.MinScoreAdd} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("behavior_values_invalid")
		}
	}
	if b.DDPct < 0 || b.MinScoreAdd < 0 || b.MinScoreAdd > 1 {
		return fmt.Errorf("behavior_values_invalid")
	}
	state, err := behaviorDigest(*b, true)
	if err != nil || state != b.StateID || !validEntryHash(b.StateID) {
		return fmt.Errorf("behavior_state_digest_invalid")
	}
	id, err := behaviorDigest(*b, false)
	if err != nil || id != b.ID || !validEntryHash(b.ID) {
		return fmt.Errorf("behavior_evidence_digest_invalid")
	}
	return nil
}

func (b *EntryBehavior) ValidateAt(ticker string, at time.Time) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if b.Ticker != ticker || at.Before(b.At) || !at.Before(b.ValidUntil) {
		return fmt.Errorf("behavior_context_expired_or_mismatched")
	}
	return nil
}
