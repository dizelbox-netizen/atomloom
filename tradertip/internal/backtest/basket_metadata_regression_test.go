package backtest

import (
	"reflect"
	"testing"
)

func metadataRequiredLegacyParams() BasketParams {
	p := entryCausalParams()
	if field := reflect.ValueOf(&p).Elem().FieldByName("RequireMetadataCoverage"); field.IsValid() {
		field.SetBool(true)
	}
	return p
}

func TestBasketMetadataRegressionRequiredMissingMetadataCannotExecute(t *testing.T) {
	r := RunBasket(entryOnceCausal{}, dataContractStocks(), metadataRequiredLegacyParams())
	if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 {
		t.Fatalf("required missing metadata reached execution: %+v", r)
	}
}

func TestBasketMetadataRegressionRequiredUnknownIntervalCannotExecute(t *testing.T) {
	s := dataContractStocks()
	s[0].IntervalMinutes = 0
	r := RunBasket(entryOnceCausal{}, s, metadataRequiredLegacyParams())
	if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 {
		t.Fatalf("strict coverage with unknown candle span reached execution: %+v", r)
	}
}
