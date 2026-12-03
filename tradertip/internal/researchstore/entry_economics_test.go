package researchstore

import "testing"

func TestResearchStoreEntryEconomicsDoesNotGrantAuthority(t *testing.T) {
	s := fixture(t)
	a, err := s.Begin("ENTRY_ECONOMICS")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Capture(map[string][]byte{"protocol": []byte(`{"scope":"development_only"}`), "source_sber": []byte(`[]`), "source_gazp": []byte(`[]`), "source_lkoh": []byte(`[]`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Finish("TESTED", []byte(`{"validated_oos":false}`), ""); err != nil {
		t.Fatal(err)
	}
	i, err := s.Inspect(a.ID())
	if err != nil || i.Start.Mode != "BACKTEST" || i.LiveAuthorized || i.EconomicsValidated || i.RuntimeAttested || i.ResumeAllowed {
		t.Fatal(i, err)
	}
}
