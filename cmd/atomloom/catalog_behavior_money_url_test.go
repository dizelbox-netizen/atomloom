package main

import "testing"

func TestMoneyCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/money.json", "money.")
}

func TestURLCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/url.json", "url.")
}

func TestParcelCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/parcel.json", "parcel.")
}
