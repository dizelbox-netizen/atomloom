package main

import (
	"encoding/json"
	"fmt"
	"reflect"

	"tradertip/internal/adaptation"
)

func replayAdaptiveControl(a Action, r adaptiveControlRead) (adaptiveEntryControl, error) {
	if r.Issue != "" || r.StartedAt.IsZero() || r.CapturedAt.Before(r.StartedAt) || r.CompletedAt.Before(r.CapturedAt) {
		return adaptiveEntryControl{}, fmt.Errorf("original adaptive control unavailable or reordered")
	}
	control, outcome := adaptiveEntryControl{}, ""
	switch r.Mode {
	case "DISABLED":
		if r.Required || r.State != "" {
			return control, fmt.Errorf("required adaptive control declared disabled")
		}
		control, outcome = adaptiveEntryControl{scale: 1}, "allowed"
	case "UNAVAILABLE":
		if !r.Required || r.State != "" {
			return control, fmt.Errorf("invalid missing adaptive controller")
		}
		outcome = "source_missing"
	case "BUSY":
		if r.State != "" {
			return control, fmt.Errorf("busy adaptive controller supplied a snapshot")
		}
		outcome = "source_busy"
	case "CAPTURED":
		view, err := adaptation.Parse([]byte(r.State))
		if err != nil || !view.AvailableAt(r.CapturedAt) {
			return control, fmt.Errorf("original adaptive state invalid or not yet available")
		}
		var wire struct {
			Config adaptation.Config
			State  adaptation.State
		}
		if json.Unmarshal(view.Artifact(), &wire) != nil {
			return control, fmt.Errorf("adaptive state unavailable")
		}
		v := adaptiveEntryValues{Config: wire.Config, LossStreak: wire.State.LossStreak, NeedsRebuild: wire.State.NeedsRebuild, ConfigInvalid: wire.State.ConfigInvalid}
		if stat, present := wire.State.Tickers[a.Ticker]; present {
			v.Statistic = &stat
		}
		control, outcome, _ = evaluateAdaptiveEntryControl(a, r.Required, r.ScoreFloor, r.TrialSize, v)
	default:
		return control, fmt.Errorf("unknown adaptive control mode")
	}
	if r.Outcome != outcome || r.Scale != control.scale || r.Trial != control.trial {
		return control, fmt.Errorf("adaptive control differs from original native inputs")
	}
	return control, nil
}

func verifyAdaptiveCapitalChecks(o *entryPreflightObservation, checks []adaptiveCapitalCheck, financial []entryEvidenceCheck) error {
	if o == nil || len(checks) == 0 || len(checks) > maxEntryEvidenceChecks {
		return fmt.Errorf("original adaptive capital checks missing or over budget")
	}
	prior := o.CompletedAt
	base := entryCapitalFraction(o.MaxOrderShare, o.RiskConfig.MaxPosShare)
	if !o.Action.Buy {
		base = entryCapitalFraction(o.MaxOrderShare, o.RiskConfig.MaxShortShare)
	}
	for _, c := range checks {
		if c.Issue != "" || c.StartedAt.Before(prior) || c.CompletedAt.Before(c.StartedAt) || c.Action != o.Action || c.BasisAt.Before(o.CompletedAt) || c.BasisAt.After(c.CompletedAt) ||
			c.Control.StartedAt.Before(c.StartedAt) || c.Control.CompletedAt.After(c.CompletedAt) || c.Equity != o.Account.Equity || c.UpperPrice != o.UpperPrice || c.BaseFraction != base || !c.Trial && c.EntryDecision != nil {
			return fmt.Errorf("adaptive capital action, clocks or financial basis differ")
		}
		prior = c.CompletedAt
		a := c.Action.action()
		a.Trial, a.EntryDecision = c.Trial, c.EntryDecision
		control, err := replayAdaptiveControl(a, c.Control)
		if err != nil {
			return err
		}
		outcome := "entry_denied"
		if c.Control.Outcome != "allowed" {
			if c.BrokerCheck != nil || c.Capacity != 0 || c.Notional != 0 {
				return fmt.Errorf("denied adaptive control invented later checks")
			}
		} else {
			if c.BrokerCheck == nil || !c.BrokerCheck.At.Equal(c.BasisAt) {
				return fmt.Errorf("original adaptive basis check missing")
			}
			found := false
			for _, f := range financial {
				if reflect.DeepEqual(f, *c.BrokerCheck) {
					found = true
					break
				}
			}
			if !found || verifyEntryEvidenceChecks(o, []entryEvidenceCheck{*c.BrokerCheck}) != nil {
				return fmt.Errorf("adaptive capital check not bound to original financial recheck")
			}
			if c.BrokerCheck.StopRisk != nil && c.BrokerCheck.StopRisk.At.After(c.CompletedAt) {
				return fmt.Errorf("adaptive broker recheck completed after its capital observation")
			}
			outcome = "basis_denied"
			if c.BrokerCheck.Outcome == "allowed" {
				if control.scale >= 1 {
					outcome = "allowed_unscaled"
					if c.Capacity != 0 || c.Notional != 0 {
						return fmt.Errorf("unscaled adaptive check invented a capital cap")
					}
				} else if base <= 0 {
					outcome = "missing_capital_basis"
					if c.Capacity != 0 || c.Notional != 0 {
						return fmt.Errorf("missing capital anchor invented a bound")
					}
				} else {
					cap := o.Account.Equity * base * control.scale
					notional := o.UpperPrice * float64(o.Action.Shares)
					if !finiteReplay(cap) || !finiteReplay(notional) || c.Capacity != cap || c.Notional != notional {
						return fmt.Errorf("adaptive capital arithmetic differs")
					}
					outcome = "allowed_scaled"
					if notional > cap {
						outcome = "cap_exceeded"
					}
				}
			} else if c.Capacity != 0 || c.Notional != 0 {
				return fmt.Errorf("invalid basis invented adaptive arithmetic")
			}
		}
		if c.Outcome != outcome {
			return fmt.Errorf("adaptive capital conclusion differs from native inputs")
		}
	}
	return nil
}
