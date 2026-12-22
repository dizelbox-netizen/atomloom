package kirovhouses

import (
	al "github.com/dizelbox-netizen/atomloom"
	"testing"
)

func matchingTestRow(id, src, addr string, x, y int64) al.Inputs {
	return al.Inputs{"id": id, "source": src, "address": addr, "lon_e6": x, "lat_e6": y}
}
func TestConservativeCrossSourceHouseGroups(t *testing.T) {
	a := matchingTestRow("m2:a", "m2bomber", "Кировская область, Гирсово, ул. Анатолия Попова, 10", 49555688, 58725705)
	b := matchingTestRow("mir:b", "mirkvartir", "Кировская область, Анатолия Попова, д. 10", 49555720, 58725720)
	got := combineGroups([]any{a, b})
	if len(got) != 1 || got[0].(al.Inputs)["second"] != "mir:b" {
		t.Fatal(got)
	}
	for _, cases := range [][]any{
		{a, b, matchingTestRow("mir:c", "mirkvartir", "Анатолия Попова, 10", 49555721, 58725722)},
		{a, matchingTestRow("mir:c", "mirkvartir", "Анатолия Попова, 11", 49555721, 58725722)},
		{a, matchingTestRow("mir:c", "mirkvartir", "Анатолия Попова, 10", 49555880, 58725722)},
		{a, matchingTestRow("mir:c", "m2bomber", "Анатолия Попова, 10", 49555721, 58725722)},
		{a, matchingTestRow("mir:c", "mirkvartir", "Гирсово", 49555721, 58725722)},
	} {
		if got := combineGroups(cases); len(got) != 0 {
			t.Fatal(got)
		}
	}
}
