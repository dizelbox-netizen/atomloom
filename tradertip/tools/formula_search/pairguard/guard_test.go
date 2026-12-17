package pairguard

import (
	"reflect"
	"testing"
	"time"
)

func TestCausal(t *testing.T) {
	p := Pair{135, "MAGN"}
	q := Pair{135, "VKCO"}
	r := Pair{71, "MAGN"}
	now := time.Unix(1800000000, 0)
	start := now.Add(-window).Unix()
	rows := []Settlement{{p, start - 1, 9999999}, {p, start, -9999999}, {p, start + 10, 200000},
		{p, start + 11, 200000}, {p, start + 12, 200000}, {p, start + 13, 200000}, {q, start + 14, 3000}, {r, start + 15, 4000}}
	copyBook := func(x []Settlement) *Book {
		b, err := New(x)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := copyBook(rows)
	after := copyBook(append(rows, Settlement{p, now.Unix(), 9000000}, Settlement{p, now.Unix() + 1, -9000000}))
	s, _ := before.Before(p, now)
	f, _ := after.Before(p, now)
	if !reflect.DeepEqual(s, f) || s.N != 5 || s.Total != -1200000 || s.Best != 200000 || s.Last != start+13 {
		t.Fatal(s, f)
	}
	for _, mode := range []string{"pause", "earned", "robust"} {
		if ok, err := s.Allow(mode); ok || err != nil {
			t.Fatal(mode)
		}
	}
	z, _ := after.Before(p, now.Add(time.Second))
	if ok, _ := z.Allow("robust"); !ok || z.Total != 2800000 || z.N != 5 {
		t.Fatal(z)
	}
	for _, u := range []Pair{q, r} {
		x, _ := after.Before(u, now)
		ok, _ := x.Allow("pause")
		positive, _ := x.Allow("earned")
		if !ok || positive || x.N != 1 {
			t.Fatal("cross-pair contamination", u)
		}
	}
	for _, seq := range [][]Settlement{nil, {rows[0], rows[0]}, {rows[1], rows[0]}, {{Pair{}, 1, 0}}} {
		if _, err := New(seq); err == nil {
			t.Fatal("bad ledger")
		}
	}
	if _, err := (*Book)(nil).Before(p, now); err == nil {
		t.Fatal("missing book")
	}
	if ok, err := s.Allow("unknown"); ok || err == nil {
		t.Fatal("unknown mode")
	}
}
func TestBounded(t *testing.T) {
	p := Pair{1, "A"}
	var rows []Settlement
	for i := int64(1); i <= 13; i++ {
		rows = append(rows, Settlement{p, i, i})
	}
	b, err := New(rows)
	if err != nil {
		t.Fatal(err)
	}
	rows[1].Return = -5000
	s, _ := b.Before(p, time.Unix(14, 0))
	if s.N != 12 || s.Total != 90 || s.Best != 13 {
		t.Fatal(s)
	}
	for _, s := range []Score{{N: 5, Total: 0, Best: 2}, {N: 5, Total: 1, Best: 2}} {
		if ok, _ := s.Allow("robust"); ok {
			t.Fatal(s)
		}
	}
}
