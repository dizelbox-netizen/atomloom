package trades

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Fixed technical expiry, matching the existing two-minute broker quote bound.
// Research and AI cannot extend it by refreshing a proposal or its metadata.
const EntrySignalTTL = 2 * time.Minute

// EntryMarketData records primary data receipt and the last source bar begin.
// BarBegin is not a last-tick timestamp or a declaration that a bar is closed.
type EntryMarketData struct {
	VolumeReceiptID string                      `json:"volumeReceiptID,omitempty"`
	BarBegin        time.Time                   `json:"barBegin"`
	ObservedAt      time.Time                   `json:"observedAt"`
	IntervalMinutes int                         `json:"intervalMinutes"`
	Dependencies    []EntryTimeframeObservation `json:"dependencies,omitempty"`
}

type EntryTimeframeObservation struct {
	VolumeReceiptID string    `json:"volumeReceiptID,omitempty"`
	BarBegin        time.Time `json:"barBegin"`
	ObservedAt      time.Time `json:"observedAt"`
	IntervalMinutes int       `json:"intervalMinutes"`
}

// A confirmed closed M15 is auxiliary context until the next M15 closes.
// The primary price and the time at which this context was read retain their
// separate two-minute freshness guards.
func (d EntryTimeframeObservation) BarValidUntil() time.Time {
	step := time.Duration(d.IntervalMinutes) * time.Minute
	if d.closedSandboxM15() {
		return d.BarBegin.Add(2 * step)
	}
	return d.BarBegin.Add(step + EntrySignalTTL)
}

func (d EntryTimeframeObservation) closedSandboxM15() bool {
	return d.IntervalMinutes == 15 && d.VolumeReceiptID != ""
}

func CopyEntryMarketData(m *EntryMarketData) *EntryMarketData {
	if m == nil {
		return nil
	}
	c := *m
	c.Dependencies = append([]EntryTimeframeObservation(nil), m.Dependencies...)
	return &c
}

func (m *EntryMarketData) Validate() error {
	if m == nil || m.BarBegin.IsZero() || m.ObservedAt.IsZero() || m.BarBegin.After(m.ObservedAt) {
		return fmt.Errorf("entry_data_time_invalid")
	}
	validReceipt := func(id string) bool {
		if id == "" {
			return true
		}
		raw, err := hex.DecodeString(id)
		return err == nil && len(raw) == 32 && strings.ToLower(id) == id
	}
	if !validReceipt(m.VolumeReceiptID) {
		return fmt.Errorf("entry_volume_receipt_invalid")
	}
	validInterval := func(i int) bool {
		switch i {
		case 1, 2, 3, 5, 10, 15, 30, 60, 120, 240, 1440:
			return true
		}
		return false
	}
	if !validInterval(m.IntervalMinutes) || len(m.Dependencies) > 4 {
		return fmt.Errorf("entry_data_interval_invalid")
	}
	if m.sandboxMinute() && (!m.BarBegin.Equal(m.BarBegin.Truncate(time.Minute)) ||
		m.BarBegin.Add(time.Minute).After(m.ObservedAt)) {
		return fmt.Errorf("entry_source_bar_unclosed")
	}
	seen := map[int]bool{}
	for _, d := range m.Dependencies {
		if !validReceipt(d.VolumeReceiptID) || !validInterval(d.IntervalMinutes) || seen[d.IntervalMinutes] || d.BarBegin.IsZero() || d.ObservedAt.IsZero() || d.BarBegin.After(d.ObservedAt) {
			return fmt.Errorf("entry_dependency_invalid")
		}
		if d.closedSandboxM15() && (!d.BarBegin.Equal(d.BarBegin.Truncate(15*time.Minute)) || d.BarBegin.Add(15*time.Minute).After(d.ObservedAt)) {
			return fmt.Errorf("entry_dependency_unclosed")
		}
		seen[d.IntervalMinutes] = true
	}
	return nil
}

func (m *EntryMarketData) ValidateFreshness(now time.Time) error {
	if err := m.Validate(); err != nil {
		return err
	}
	if now.IsZero() || now.Before(m.ObservedAt) {
		return fmt.Errorf("entry_data_from_future")
	}
	if now.Sub(m.ObservedAt) > EntrySignalTTL {
		return fmt.Errorf("entry_data_observation_expired")
	}
	// This is only a coverage bound. A source without last-update timestamps
	// cannot establish how recently a still-forming candle actually changed.
	if m.BarExpired(now) {
		return fmt.Errorf("entry_source_bar_expired")
	}
	for _, d := range m.Dependencies {
		if d.ObservedAt.After(now) || now.Sub(d.ObservedAt) > EntrySignalTTL || now.After(d.BarValidUntil()) {
			return fmt.Errorf("entry_dependency_expired_or_future")
		}
	}
	return nil
}

// A confirmed Sandbox M1 represents a specific closed minute. Once the
// following minute closes it must not authorize a new order.
func (m EntryMarketData) BarValidUntil() time.Time {
	step := time.Duration(m.IntervalMinutes) * time.Minute
	if m.sandboxMinute() {
		return m.BarBegin.Add(2 * step)
	}
	return m.BarBegin.Add(step + EntrySignalTTL)
}

func (m EntryMarketData) BarExpired(now time.Time) bool {
	until := m.BarValidUntil()
	if m.sandboxMinute() {
		return !now.Before(until)
	}
	return now.After(until)
}

func (m EntryMarketData) sandboxMinute() bool {
	return m.IntervalMinutes == 1 && m.VolumeReceiptID != ""
}

// Called only before new exposure. An execution received later must still be
// accounted against its original decision, even after that decision expires.
func (d *EntryDecision) ValidateFreshness(now time.Time, requireMarket bool) error {
	if d == nil {
		return fmt.Errorf("entry_decision_missing")
	}
	if err := d.Validate(); err != nil {
		return err
	}
	if now.IsZero() || now.Before(d.At) {
		return fmt.Errorf("entry_decision_from_future")
	}
	if now.Sub(d.At) > EntrySignalTTL {
		return fmt.Errorf("entry_decision_expired")
	}
	if d.Market == nil {
		if requireMarket {
			return fmt.Errorf("entry_market_data_missing")
		}
		return nil
	}
	return d.Market.ValidateFreshness(now)
}
