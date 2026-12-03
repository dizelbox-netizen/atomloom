package researchstore

import "testing"

func TestResearchStoreResolutionKindNeverGrantsTradingAuthority(t *testing.T) {
	s := fixture(t)
	a, e := s.Begin("EXECUTION_RESOLUTION")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Capture(map[string][]byte{"case": []byte(`{"scope":"conditional_orders"}`)}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{"portfolio_return_available":false}`), ""); e != nil {
		t.Fatal(e)
	}
	state, e := s.Inspect(a.ID())
	if e != nil || state.Start.Mode != "BACKTEST" || state.State != "TESTED" || state.ResumeAllowed || state.LiveAuthorized || state.EconomicsValidated || state.RuntimeAttested {
		t.Fatal("resolution gave authority", state, e)
	}
}
