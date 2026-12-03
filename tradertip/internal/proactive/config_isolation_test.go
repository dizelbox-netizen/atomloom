package proactive

import "testing"

func TestControllerOwnsConfigurationAndPriorityMaps(t *testing.T) {
	cfg := DefaultCfg()
	cfg.Enabled = true
	c := New(cfg)
	original := c.Config().Forbidden[0]
	cfg.Forbidden[0].From = 999
	view := c.Config()
	view.Forbidden[0].To = 999
	if c.Config().Forbidden[0] != original {
		t.Fatal("controller configuration aliases input or getter")
	}
	p := map[string]float64{"A": 10, "B": 1}
	c.SetPriorities(p)
	p["B"] = 100
	if c.rankOf("A") != 0 {
		t.Fatal("external priorities changed the attached state")
	}
}

func TestRulesSnapshotPreservesHiddenFlagsAndOwnsCollections(t *testing.T) {
	if err := CheckRulesSnapshotContract(); err != nil {
		t.Fatal(err)
	}
	r := &Rules{Schema: RulesSchema, Rules: []Rule{{Name: "S2_scale_out", Action: "exit_partial", ScalePct: .5, Enabled: false}}}
	r.Enable("S2_scale_out")
	r.Enable("additional")
	s := r.Snapshot()
	c := r.Clone()
	if !s.Enabled["S2_scale_out"] || !s.Enabled["additional"] || s.Rules[0].Enabled {
		t.Fatal("actual and declared activation were conflated")
	}
	s.Enabled["S2_scale_out"] = false
	s.Rules[0].ScalePct = .9
	r.Enable("later")
	if !c.Enabled("S2_scale_out") || c.Enabled("later") || c.ScalePct("S2_scale_out") != .5 {
		t.Fatal("cloned rules retain shared collections")
	}
}
