package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMoneyArithmetic(t *testing.T) {
	var r al.Registry
	if err := moneyArithmetic(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	m := func(code string, minor int64) al.Inputs { return al.Inputs{"currency": code, "minor": minor} }
	p := func(a, b any) al.Inputs { return al.Inputs{"left": a, "right": b} }
	s := func(code string, values ...any) al.Inputs {
		return al.Inputs{"amounts": append([]any{}, values...), "currency": code}
	}
	usd := func(v int64) al.Inputs { return m("USD", v) }
	eur := func(v int64) al.Inputs { return m("EUR", v) }
	max, min := usd(math.MaxInt64), usd(math.MinInt64)
	many := make([]any, arithmeticMoneyMaxAmounts+1)
	for i := range many {
		many[i] = usd(0)
	}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"add", p(min, max), usd(-1), ""},
		{"add", p(max, usd(1)), nil, al.Invalid},
		{"add", p(usd(1), eur(1)), nil, al.Invalid},
		{"subtract", p(min, min), usd(0), ""},
		{"subtract", p(usd(0), min), nil, al.Invalid},
		{"compare", p(min, max), int64(-1), ""},
		{"compare", p(max, min), int64(1), ""},
		{"compare", p(min, min), int64(0), ""},
		{"compare", p(usd(1), eur(1)), nil, al.Invalid},
		{"multiply", al.Inputs{"amount": usd(1), "factor": int64(math.MinInt64)}, min, ""},
		{"multiply", al.Inputs{"amount": min, "factor": int64(-1)}, nil, al.Invalid},
		{"multiply", al.Inputs{"amount": min, "factor": int64(0)}, usd(0), ""},
		{"sum", s("USD", max, max, min, min, usd(3)), usd(1), ""},
		{"sum", s("USD"), usd(0), ""},
		{"sum", s("usd"), nil, al.Invalid},
		{"sum", s("USD", eur(1)), nil, al.Invalid},
		{"sum", s("USD", usd(1), al.Inputs{"currency": "USD", "minor": "1"}), nil, al.Invalid},
		{"sum", s("USD", min, usd(-1)), nil, al.Invalid},
		{"sum", s("USD", many...), nil, al.Limit},
		{"sum", s("USD", many[:arithmeticMoneyMaxAmounts]...), usd(0), ""},
		{"totals_by_currency", al.Inputs{"amounts": []any{max, eur(2), max, min, min, eur(-1)}}, []any{eur(1), usd(-2)}, ""},
		{"totals_by_currency", al.Inputs{"amounts": []any{}}, []any{}, ""},
		{"totals_by_currency", al.Inputs{"amounts": []any{eur(1), max, max}}, nil, al.Invalid},
		{"totals_by_currency", al.Inputs{"amounts": many}, nil, al.Limit},
	} {
		got, err := c.Invoke(context.Background(), "money."+tc.name+"@1.0.0", tc.in, al.Limits{Bytes: 4 << 20})
		if tc.code != "" {
			if !al.Is(err, tc.code) {
				t.Fatalf("%s: want %s, got %v (%v)", tc.name, tc.code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(tc.want, got) {
			t.Fatalf("%s: want %v, got %v (%v)", tc.name, tc.want, got, err)
		}
	}
}
