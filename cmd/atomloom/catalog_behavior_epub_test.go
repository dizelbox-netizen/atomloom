package main

import "testing"

func TestEPUBCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/epub.json", "epub.")
}
