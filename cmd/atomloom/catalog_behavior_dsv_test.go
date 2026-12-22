package main

import "testing"

func TestDSVCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/dsv.json", "dsv.")
}
