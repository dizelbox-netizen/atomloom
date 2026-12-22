package std

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const chartPointsAtom = "chart.svg_points_int@1.0.0"

func svgPointInputs(rows []any) al.Inputs {
	return al.Inputs{"rows": rows, "time": "at", "value": "reading", "title": "Observed <values> & gaps",
		"time_label": "Capture tick", "value_label": "Reading", "width": int64(640), "height": int64(320)}
}

func svgPointRow(t, value int64) al.Inputs { return al.Inputs{"at": t, "reading": value} }

func svgCircleAttrs(t *testing.T, source string) []string {
	t.Helper()
	allowed := map[string]bool{"svg": true, "title": true, "desc": true, "rect": true, "g": true, "text": true, "line": true, "circle": true}
	result := []string{}
	lines := 0
	reader := xml.NewDecoder(strings.NewReader(source))
	for {
		tok, err := reader.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch item := tok.(type) {
		case xml.ProcInst, xml.Directive:
			t.Fatalf("unexpected active XML form: %T", item)
		case xml.StartElement:
			if item.Name.Space != "http://www.w3.org/2000/svg" || !allowed[item.Name.Local] {
				t.Fatalf("unexpected element %v", item.Name)
			}
			attrs := map[string]string{}
			for _, a := range item.Attr {
				if a.Name.Space != "" || strings.HasPrefix(a.Name.Local, "on") || a.Name.Local == "href" {
					t.Fatalf("unexpected attribute: %v", a.Name)
				}
				attrs[a.Name.Local] = a.Value
			}
			if item.Name.Local == "line" {
				lines++
				if attrs["x1"] != attrs["x2"] && attrs["y1"] != attrs["y2"] {
					t.Fatal("connected observations")
				}
			}
			if item.Name.Local == "circle" {
				result = append(result, fmt.Sprintf("%s,%s,r%s", attrs["cx"], attrs["cy"], attrs["r"]))
			}
		}
	}
	if lines != 2 {
		t.Fatalf("expected exactly two axes; got %d lines", lines)
	}
	return result
}

func TestSVGPointsIntCoordinates(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(chartPointsAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.String ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"rows": al.Records, "time": al.String, "value": al.String,
			"title": al.String, "time_label": al.String, "value_label": al.String, "width": al.Int, "height": al.Int}) {
		t.Fatal("unexpected point-chart contract")
	}
	const lo, hi = -1 << 63, 1<<63 - 1
	tests := []struct {
		rows   []any
		coords []string
		tokens []string
	}{
		{[]any{svgPointRow(0, -9), svgPointRow(10, 0), svgPointRow(100, 9)},
			[]string{"150,258,r4", "195,163,r4", "608,68,r4"},
			[]string{"Observed &lt;values&gt; &amp; gaps", "Capture tick: 10 · Reading: 0", `text-anchor="start">0<`, `text-anchor="end">100<`}},
		{[]any{svgPointRow(lo, lo), svgPointRow(-1, 0), svgPointRow(0, 0), svgPointRow(1, 0), svgPointRow(hi, hi)},
			[]string{"150,258,r4", "378,163,r4", "379,163,r4", "379,163,r4", "608,68,r4"},
			[]string{"Capture tick: -9223372036854775808 · Reading: -9223372036854775808", "Capture tick: 9223372036854775807 · Reading: 9223372036854775807"}},
		{[]any{svgPointRow(7, 9)}, []string{"379,163,r4"}, []string{`text-anchor="middle">7<`, `text-anchor="end">9<`}},
		{[]any{svgPointRow(0, 0), svgPointRow(1, 0), svgPointRow(10, 0)},
			[]string{"150,163,r4", "195,163,r4", "608,163,r4"}, []string{"Reading: 0"}},
	}
	for _, tc := range tests {
		in := svgPointInputs(tc.rows)
		source, err := c.Invoke(context.Background(), chartPointsAtom, in, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		s := source.(string)
		if a := svgCircleAttrs(t, s); !reflect.DeepEqual(a, tc.coords) {
			t.Fatalf("circle geometry %v, want %v", a, tc.coords)
		}
		for _, word := range tc.tokens {
			if !strings.Contains(s, word) {
				t.Errorf("missing exact label %q", word)
			}
		}
		if again, e := c.Invoke(context.Background(), chartPointsAtom, in, al.Limits{}); e != nil || again != source {
			t.Fatalf("nondeterministic: %v", e)
		}
	}
}

func TestSVGPointsIntValidation(t *testing.T) {
	base := []any{svgPointRow(0, 0), svgPointRow(100, 1)}
	rejected := func(field string, v any, code al.Code) {
		t.Helper()
		i := svgPointInputs(base)
		i[field] = v
		out, err := svgPointsInt(i)
		if out != nil || !al.Is(err, code) {
			t.Errorf("%s unexpected nil=%v error=%v", field, out == nil, err)
		}
	}
	rejected("rows", []any{}, al.Invalid)
	rejected("rows", []any{svgPointRow(5, 1), svgPointRow(5, 4)}, al.Invalid)
	rejected("rows", []any{svgPointRow(5, 1), svgPointRow(3, 4)}, al.Invalid)
	rejected("rows", []any{svgPointRow(5, 1), al.Inputs{"at": int64(6), "reading": "2"}}, al.Invalid)
	rejected("rows", []any{svgPointRow(5, 1), al.Inputs{"reading": int64(6)}}, al.Invalid)
	for field, boundary := range map[string]int64{"width": 559, "height": 219} {
		rejected(field, boundary, al.Invalid)
	}
	rejected("width", int64(1601), al.Limit)
	rejected("height", int64(1201), al.Limit)
	rejected("time", "reading", al.Invalid)
	rejected("time", "", al.Invalid)
	rejected("time_label", "\x00", al.Invalid)
	rejected("value_label", "x\u202ex", al.Invalid)
	rejected("value_label", "x\uffff", al.Invalid)
	rejected("time_label", strings.Repeat("A", 49), al.Invalid)
	rejected("title", strings.Repeat("a", 65), al.Invalid)
	rejected("title", "\xff", al.Invalid)
	many := []any{}
	for i := range 65 {
		many = append(many, svgPointRow(int64(i), int64(i)%3))
	}
	rejected("rows", many, al.Limit)
	for _, d := range [][2]int64{{560, 220}, {1600, 1200}} {
		in := svgPointInputs(many[:64])
		in["width"], in["height"] = d[0], d[1]
		in["value_label"], in["time_label"] = strings.Repeat("W", 48), `<script>&" ' `
		in["title"] = strings.Repeat("W", 64)
		got, err := svgPointsInt(in)
		if err != nil {
			t.Fatal(err)
		}
		s := got.(string)
		if len(svgCircleAttrs(t, s)) != 64 || strings.Contains(s, `textLength="`) != (d[0] == 560) || !strings.Contains(s, `&lt;script&gt;&amp;`) {
			t.Fatal("missing full marker count, label constraint or escaped XML")
		}
	}
}
