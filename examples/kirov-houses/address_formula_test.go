package kirovhouses

import (
	"context"
	"os"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestAddressKeyBundleMatchesLegacyOnSyntheticAddresses(t *testing.T) {
	raw, e := os.ReadFile("../address-key-review/address-key.loom")
	if e != nil {
		t.Fatal(e)
	}
	p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	check := func(input string) {
		t.Helper()
		got, e := p.Run(context.Background(), al.Inputs{"address": input})
		if e != nil || got["key"] != joinAddress(input) {
			t.Fatalf("%q got %v, legacy %q: %v", input, got, joinAddress(input), e)
		}
	}
	for _, prefix := range []string{"", "Условная область, ", "Станция, Подъезд, ", " ,,"} {
		for _, street := range []string{"ул. Берёзовая", "Малая-Лесная ул.", "УЛИЦА", "ул лесная улица",
			"Лесной район", "СНТ Синяя Горка", "", "...", "Линия ٧", "ABC УЛ.", "Улица 8-я"} {
			for _, number := range []string{"10", "д. 4/2Б", "дом 18-А", "99a-5", "100000", "", " 7 "} {
				check(prefix + street + ", " + number)
			}
		}
	}
	for _, s := range []string{"", "Склад", "Дом 7", "Станция, улица\nЛесная, 9"} {
		check(s)
	}
}
