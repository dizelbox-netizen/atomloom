package std

import (
	"encoding/xml"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	svgBarMaxRows    = 64
	svgBarPlotLeft   = 216
	svgBarPlotRight  = 160
	svgBarPlotTop    = 46
	svgBarPlotBottom = 24
)

func registerSVGBar(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "label": al.String, "value": al.String, "width": al.Int, "height": al.Int, "title": al.String}
	if e := add(r, "chart.svg_bar_int", ports, al.String, svgBarInt); e != nil {
		return e
	}
	if e := add(r, "chart.bar_layout_int", ports, al.Object, svgBarLayoutInt); e != nil {
		return e
	}
	return registerSVGPoints(r)
}

type chartBarLayout struct {
	width, height, axis int64
	title               string
	rows                []chartBarRow
}

type chartBarRow struct {
	label, decimal, sign string
	x, width, y          int64 // y is the top of the fixed 12 px bar rectangle.
}

func svgBarLayoutInt(in al.Inputs) (any, error) {
	layout, e := buildChartBarLayout(in)
	if e != nil {
		return nil, e
	}
	rows := make([]al.Inputs, 0, len(layout.rows))
	for _, r := range layout.rows {
		rows = append(rows, al.Inputs{"label": r.label, "decimal_value": r.decimal, "sign": r.sign,
			"x": r.x, "width": r.width, "y": r.y})
	}
	return al.Inputs{"width": layout.width, "height": layout.height, "axis_x": layout.axis,
		"title": layout.title, "rows": rows}, nil
}

func svgBarTextOK(s string, bytes, runes int) bool {
	if strings.TrimSpace(s) == "" || len(s) > bytes || !utf8.ValidString(s) || utf8.RuneCountInString(s) > runes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r >= 0xfdd0 && r <= 0xfdef || r&0xfffe == 0xfffe {
			return false
		}
	}
	return true
}

// The conversion is exact integer floor even when the span includes both
// signed int64 endpoints. It is diagram scaling, not numerical rounding
// of the labels (which retain the exact original decimal).
func svgBarPosition(v, low, high, width int64) int64 {
	return svgBarPlotLeft + chartIntegerOffset(v, low, high, width)
}

func chartIntegerOffset(v, low, high, width int64) int64 {
	if low == high {
		return width / 2
	}
	n := new(big.Int).Sub(big.NewInt(v), big.NewInt(low))
	n.Mul(n, big.NewInt(width))
	d := new(big.Int).Sub(big.NewInt(high), big.NewInt(low))
	return n.Quo(n, d).Int64()
}

func buildChartBarLayout(in al.Inputs) (chartBarLayout, error) {
	var bad chartBarLayout
	rows := in["rows"].([]any)
	key, field := in["label"].(string), in["value"].(string)
	title := in["title"].(string)
	w, h := in["width"].(int64), in["height"].(int64)
	if len(rows) > svgBarMaxRows || w > 1600 || h > 2048 {
		return bad, al.Reject(al.Limit)
	}
	if len(rows) == 0 || w < 480 || h < 120 || key == field || !svgBarTextOK(key, 128, 64) ||
		!svgBarTextOK(field, 128, 64) || !svgBarTextOK(title, 192, 64) {
		return bad, al.Reject(al.Invalid)
	}
	band := (h - svgBarPlotTop - svgBarPlotBottom) / int64(len(rows))
	if band < 18 {
		return bad, al.Reject(al.Invalid)
	}
	type reading struct {
		label string
		value int64
	}
	points := make([]reading, 0, len(rows))
	var low, high int64
	for _, raw := range rows {
		row := raw.(al.Inputs)
		s, labelOK := row[key].(string)
		n, valueOK := row[field].(int64)
		if !labelOK || !valueOK || !svgBarTextOK(s, 96, 24) {
			return bad, al.Reject(al.Invalid)
		}
		low, high = min(low, n), max(high, n)
		points = append(points, reading{s, n})
	}

	width := w - svgBarPlotLeft - svgBarPlotRight
	zero := svgBarPosition(0, low, high, width)
	layout := chartBarLayout{width: w, height: h, axis: zero, title: title, rows: make([]chartBarRow, 0, len(points))}
	for i, p := range points {
		y := svgBarPlotTop + int64(i)*band + band/2
		x := svgBarPosition(p.value, low, high, width)
		sign := "zero"
		if p.value < 0 {
			sign = "negative"
		} else if p.value > 0 {
			sign = "positive"
		}
		layout.rows = append(layout.rows, chartBarRow{label: p.label, decimal: strconv.FormatInt(p.value, 10), sign: sign,
			x: min(zero, x), width: max(zero, x) - min(zero, x), y: y - 6})
	}
	return layout, nil
}

func svgBarInt(in al.Inputs) (any, error) {
	layout, e := buildChartBarLayout(in)
	if e != nil {
		return nil, e
	}
	w, h, zero, title := layout.width, layout.height, layout.axis, layout.title

	var out strings.Builder
	text := func(s string) { _ = xml.EscapeText(&out, []byte(s)) }
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img">`, w, h, w, h)
	out.WriteString("<title>")
	text(title)
	out.WriteString("</title>")
	out.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/><g font-family="sans-serif" fill="#172334">`)
	out.WriteString(`<text x="12" y="28" font-size="18">`)
	text(title)
	out.WriteString("</text>")
	fmt.Fprintf(&out, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#53657a"/>`, zero, svgBarPlotTop, zero, h-svgBarPlotBottom)
	for _, p := range layout.rows {
		fill := "#2165a3"
		if p.sign == "negative" {
			fill = "#a7482b"
		}
		fmt.Fprintf(&out, `<g><rect x="%d" y="%d" width="%d" height="12" fill="%s"/><text x="12" y="%d" font-size="13">`, p.x, p.y, p.width, fill, p.y+10)
		text(p.label)
		fmt.Fprintf(&out, `</text><text x="%d" y="%d" font-size="13" text-anchor="end">%s</text></g>`, w-12, p.y+10, p.decimal)
	}
	fmt.Fprintf(&out, `<text x="%d" y="%d" font-size="12" text-anchor="middle">0</text></g></svg>`, zero, h-6)
	return out.String(), nil
}
