package exitlimit

import (
	"github.com/shopspring/decimal"
	"testing"
)

func TestBound(t *testing.T) {
	d := decimal.RequireFromString
	q := Quote{d("100"), d("100.05"), d("0.9995"), d("100.60"), d("0.01"), d("0.8"), d("0"), d("0.001")}
	check := func(want string) {
		t.Helper()
		got, ok := Bound(q)
		if ok != (want != "") || ok && !got.Equal(d(want)) {
			t.Fatalf("got %v, %v, want %q", got, ok, want)
		}
	}
	check("100.21")
	q.Noise = d("0.035")
	check("100.57")
	q.Limit = d("100.6")
	q.Noise = d("0")
	check("100.6")
	q.Limit = d("100.20")
	check("")
	q.MinReturn = d("-0.005")
	check("")
	q.Low, q.Limit, q.Noise = d("99"), d("99.9"), d("0.5")
	check("99.60")
	q.Low = d("99.73")
	check("99.74")
	q.Low = d("99.739")
	check("99.74")
	q.Low = d("99.90")
	check("")
	q.Limit = d("100.005")
	check("")
	q.Tick = decimal.Zero
	check("")
}
func TestNoRoundingBelowBoundary(t *testing.T) {
	d := decimal.RequireFromString
	q := Quote{d("100"), d("100"), d("1"), d("101.5"), d("0.5"), d("3"), d("0"), d("0.005")}
	for _, want := range []string{"100.5", "101"} {
		if price, ok := Bound(q); !ok || !price.Equal(d(want)) {
			t.Fatal(price, ok)
		}
		q.CreditFactor = d("0.99999999999999999999")
	}
}
