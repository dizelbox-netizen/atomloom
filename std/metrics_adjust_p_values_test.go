package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

func pAdjustRow(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
func TestAdjustPValuesExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{pAdjustRow("4", "100"), pAdjustRow("1", "100"), pAdjustRow("3", "100"), pAdjustRow("2", "200"), pAdjustRow("0", "17"), pAdjustRow("3", "3")}
	want := []any{}
	for i, v := range []struct{ p, h, b al.Inputs }{
		{pAdjustRow("1", "25"), pAdjustRow("9", "100"), pAdjustRow("6", "125")},
		{pAdjustRow("1", "100"), pAdjustRow("1", "20"), pAdjustRow("1", "50")},
		{pAdjustRow("3", "100"), pAdjustRow("9", "100"), pAdjustRow("9", "200")},
		{pAdjustRow("1", "100"), pAdjustRow("1", "20"), pAdjustRow("1", "50")},
		{pAdjustRow("0", "1"), pAdjustRow("0", "1"), pAdjustRow("0", "1")},
		{pAdjustRow("1", "1"), pAdjustRow("1", "1"), pAdjustRow("1", "1")},
	} {
		want = append(want, al.Inputs{"ordinal": int64(i), "p": v.p, "holm": v.h, "benjamini_hochberg": v.b})
	}
	got, e := c.Invoke(t.Context(), "metrics.adjust_p_values@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v want %#v", got, e, want)
	}
}
func TestAdjustPValuesBounds(t *testing.T) {
	direct := func(rows []any) (any, error) { return adjustPValues(t.Context(), al.Inputs{"rows": rows}) }
	for _, row := range []any{nil, true, "x", pAdjustRow("01", "1"), pAdjustRow("+1", "5"), pAdjustRow("-1", "5"), pAdjustRow("1", "0"), pAdjustRow("2", "1"), pAdjustRow("", "1"), pAdjustRow("1", "1.0"), pAdjustRow("1", "1e2"), pAdjustRow("1e0", "5"), pAdjustRow("１", "2"), pAdjustRow("1", strings.Repeat("9", 321)), al.Inputs{"numerator": "1"}, al.Inputs{"numerator": "1", "denominator": "2", "extra": true}, al.Inputs{"numerator": int64(1), "denominator": "2"}} {
		if v, e := direct([]any{pAdjustRow("0", "1"), row}); e == nil || v != nil {
			t.Fatalf("invalid accepted %#v", row)
		}
	}
	if v, e := direct(nil); e == nil || v != nil {
		t.Fatal("empty accepted")
	}
	d := new(big.Int).Lsh(big.NewInt(1), 1023).String()
	for _, row := range []al.Inputs{pAdjustRow("1", d), pAdjustRow("1", strings.Repeat("9", 320))} {
		if v, e := direct([]any{row}); e != nil || v == nil {
			t.Fatalf("wide rational rejected: %v", e)
		}
	}
	rows := make([]any, pAdjustCap+1)
	for i := range rows {
		rows[i] = pAdjustRow("0", "1")
	}
	if v, e := direct(rows[:pAdjustCap]); e != nil || v == nil {
		t.Fatalf("cap rejected %v", e)
	}
	if v, e := direct(rows); e == nil || v != nil {
		t.Fatal("cap plus one accepted")
	}
	for i := range rows {
		rows[i] = pAdjustRow("1", strings.Repeat("9", 320))
	}
	if v, e := direct(rows[:pAdjustCap]); e == nil || v != nil {
		t.Fatal("large output accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := adjustPValues(ctx, al.Inputs{"rows": rows[:1]}); e == nil || v != nil {
		t.Fatal("cancel accepted")
	}
}
