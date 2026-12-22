package main

import "testing"

func TestGPXCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/gpx.json", "gpx.")
}
