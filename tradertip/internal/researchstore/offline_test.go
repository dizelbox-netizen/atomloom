package researchstore

import "testing"

func TestResearchStoreOfflineStockEnvelopeIsBoundedAndHasNoAuthority(t *testing.T) {
	s := fixture(t)
	a, e := s.Begin("OFFLINE_STOCK_RESEARCH")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Capture(map[string][]byte{"request": []byte(`{"mode":"BACKTEST"}`)}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{"live_authorized":false}`), ""); e != nil {
		t.Fatal(e)
	}
	state, e := s.Inspect(a.ID())
	if e != nil || state.State != "TESTED" || state.Start.Mode != "BACKTEST" || state.ResumeAllowed || state.LiveAuthorized || state.EconomicsValidated || state.RuntimeAttested {
		t.Fatal("offline envelope gained authority", state, e)
	}
	if _, e = s.Begin("OFFLINE_LIVE_RESEARCH"); e == nil {
		t.Fatal("arbitrary kind admitted")
	}
}
