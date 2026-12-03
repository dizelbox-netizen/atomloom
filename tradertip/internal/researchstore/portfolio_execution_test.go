package researchstore

import "testing"

func TestResearchStoreExecutionPortfolioKindNeverGrantsTradingAuthority(t *testing.T) {
	s := fixture(t)
	a, err := s.Begin("EXECUTION_PORTFOLIO")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Capture(map[string][]byte{"matrix": []byte(`{"max_cases":6,"scope":"historical_execution_diagnostic"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Finish("TESTED", []byte(`{"validated_oos":false,"live_authorized":false}`), ""); err != nil {
		t.Fatal(err)
	}
	state, err := s.Inspect(a.ID())
	if err != nil || state.State != "TESTED" || state.Start.Mode != "BACKTEST" || state.LiveAuthorized || state.ResumeAllowed || state.EconomicsValidated || state.RuntimeAttested {
		t.Fatal("historical matrix granted authority", state, err)
	}
}
