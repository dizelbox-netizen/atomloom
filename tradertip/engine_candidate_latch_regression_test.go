package main

import "testing"

// Uses only pre-fix APIs and reproduces against the frozen source-before code.
func TestCandidateLatchRegressionRetainedPolicyChangesConfiguration(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	before, err := e.captureConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	e.SetParamProvider(nil)
	after, err := e.captureConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	if before.Info().ID == after.Info().ID {
		t.Fatal("retained mandatory policy is invisible in configuration identity")
	}
}
