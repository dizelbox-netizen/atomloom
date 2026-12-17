// Command requirements measures the minimum lookback for each offline simulation.
// Match the clock used by the shared-account replay, including its entry window.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"tradertip/internal/formulamarket"
	"tradertip/internal/strategyformula"
)

func main() {
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var r strategyformula.Rules
		if err := dec.Decode(&r); err == io.EOF {
			return
		} else if err != nil {
			panic(err)
		}
		s, err := strategyformula.Compile(r)
		if err != nil {
			panic(err)
		}
		p := formulamarket.MinutePolicy{SessionFrom: 600, EntryFrom: 605, EntryUntil: 1112, SessionUntil: 1120}
		history := p.WithFormulaHistory(s).HistorySessions
		if err := enc.Encode(map[string]any{"version": s.ID(), "history": history}); err != nil {
			panic(fmt.Errorf("write lookback: %w", err))
		}
	}
}
