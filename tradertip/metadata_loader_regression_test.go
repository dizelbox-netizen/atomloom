package main

import (
	"context"
	"testing"
)

func TestMetadataRegressionLoaderCannotInventMissingLot(t *testing.T) {
	stocks := loadBasketStocks(context.Background(), fakeLotSource{}, []Stock{{Ticker: "UNKNOWN"}}, 60, 1, nil)
	if len(stocks) != 1 || stocks[0].Lot != 0 {
		t.Fatalf("absent lot became an executable assumption: %+v", stocks)
	}
}
