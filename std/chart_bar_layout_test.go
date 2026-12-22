package std

import (
	"context"
	"encoding/xml"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestChartBarLayoutInt(t *testing.T) {
	r := new(al.Registry)
	if e := registerSVGBar(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	rows := []any{al.Inputs{"name": "right", "n": int64(1<<63 - 1)}, al.Inputs{"name": "left", "n": int64(-1 << 63)}, al.Inputs{"name": "zero", "n": int64(0)}, al.Inputs{"name": "quarter", "n": int64(1 << 62)}}
	input := al.Inputs{"rows": rows, "width": int64(640), "height": int64(200), "title": "Audit & focus", "label": "name", "value": "n"}
	call := func(key string) (any, error) {
		return c.Invoke(context.Background(), key+"@1.0.0", input, al.Limits{})
	}
	got, e := call("chart.bar_layout_int")
	if e != nil {
		t.Fatal(e)
	}
	wantRow := func(label, decimal, sign string, x, width, y int64) al.Inputs {
		return al.Inputs{"label": label, "decimal_value": decimal, "sign": sign, "x": x, "width": width, "y": y}
	}
	want := al.Inputs{"width": int64(640), "height": int64(200), "axis_x": int64(348), "title": "Audit & focus", "rows": []any{
		wantRow("right", "9223372036854775807", "positive", 348, 132, 56),
		wantRow("left", "-9223372036854775808", "negative", 216, 132, 88),
		wantRow("zero", "0", "zero", 348, 0, 120),
		wantRow("quarter", "4611686018427387904", "positive", 348, 66, 152),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	render, e := call("chart.svg_bar_int")
	if e != nil {
		t.Fatal(e)
	}
	decoder := xml.NewDecoder(strings.NewReader(render.(string)))
	var bars []string
	for {
		tok, e := decoder.Token()
		if e != nil {
			break
		}
		elem, ok := tok.(xml.StartElement)
		if !ok || elem.Name.Local != "rect" {
			continue
		}
		attrs := map[string]string{}
		for _, attr := range elem.Attr {
			attrs[attr.Name.Local] = attr.Value
		}
		if attrs["height"] != "12" {
			continue
		}
		bars = append(bars, attrs["x"]+":"+attrs["width"]+":"+attrs["y"])
	}
	expected := []string{}
	for _, raw := range want["rows"].([]any) {
		row := raw.(al.Inputs)
		expected = append(expected, strconv.FormatInt(row["x"].(int64), 10)+":"+strconv.FormatInt(row["width"].(int64), 10)+":"+strconv.FormatInt(row["y"].(int64), 10))
	}
	if !reflect.DeepEqual(bars, expected) {
		t.Fatal("SVG and layout geometry diverged")
	}
	input["rows"] = append(rows, al.Inputs{"name": "bad", "n": "7"})
	for _, op := range []string{"chart.bar_layout_int", "chart.svg_bar_int"} {
		if v, e := call(op); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("%s invalid tail differs: %v/%v", op, v, e)
		}
	}
}
