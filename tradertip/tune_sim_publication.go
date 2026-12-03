package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/simarchive"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// The caller's accepted research/settlement gates run before this persistence
// boundary. Publishing diagnostics grants no execution or learning authority.
func publishTuneSimulationArtifacts(dataRoot string, all []trades.Trade, h simHistory) error {
	if h.Trades != len(all) {
		return fmt.Errorf("tune-sim: summary/trade count mismatch")
	}
	if _, err := time.Parse(time.RFC3339, h.BuiltAt); err != nil {
		return fmt.Errorf("tune-sim: invalid report build time: %w", err)
	}
	byMonth := map[string][]trades.Trade{}
	seen := map[string]bool{}
	pnl := 0.
	for _, tr := range all {
		entry, err := time.Parse(time.RFC3339, tr.EntryTime)
		if err != nil || tr.ID == "" || seen[tr.ID] || !simFinite(tr.PnL) {
			return fmt.Errorf("tune-sim: invalid/duplicate trade publication record")
		}
		seen[tr.ID] = true
		pnl += tr.PnL
		month := entry.In(time.FixedZone("MSK", 10800)).Format("2006-01")
		byMonth[month] = append(byMonth[month], tr)
	}
	if !simClose(pnl, h.PnL) {
		return fmt.Errorf("tune-sim: summary/trade PnL mismatch")
	}
	h.PublicationState = "atomic_generation"
	h.PublicationID = "" // inserted from the outer content identity on read
	files := map[string]json.RawMessage{}
	for month, records := range byMonth {
		raw, err := json.Marshal(records)
		if err != nil {
			return err
		}
		files["trades/"+month+".json"] = raw
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	files["summary.json"] = raw
	tbl := tune.BuildTable(all, tune.DefaultBootstrap)
	tbl.Status = "bootstrap-proposed-sim"
	tbl.BuiltAt = h.BuiltAt
	proposal := struct {
		*tune.Table
		SimulationSource struct {
			Status   string                       `json:"status"`
			Research *backtest.BasketResearchInfo `json:"research,omitempty"`
			Attempt  *backtest.BasketAttempt      `json:"attempt,omitempty"`
		} `json:"simulationSource"`
	}{Table: tbl}
	proposal.SimulationSource.Status = h.Status
	proposal.SimulationSource.Research = h.Research
	proposal.SimulationSource.Attempt = h.Attempt
	raw, err = json.Marshal(proposal)
	if err != nil {
		return err
	}
	files["bootstrap.json"] = raw
	ref, err := simarchive.Publish(dataRoot, files)
	if err != nil {
		return fmt.Errorf("tune-sim publication %s: %w; inspect selected report before retry", ref.SHA256, err)
	}
	log.Printf("[tune-sim] выбран полный отчёт %s: сделок %d, P/L %+.2f ₽, PF %s; исследовательских ячеек %d, осей %d; допуск к торговле не выдан",
		ref.SHA256, len(all), h.PnL, simRatioText(h.PF, h.PFState), len(tbl.Cells), len(tbl.Axes))
	return nil
}
