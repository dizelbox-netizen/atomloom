package std

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	svgPointMaxRows    = 64
	svgPointPlotLeft   = 150
	svgPointPlotRight  = 32
	svgPointPlotTop    = 68
	svgPointPlotBottom = 62
)

type chartPoint struct{ at, value int64 }

func registerSVGPoints(r *al.Registry) error {
	return add(r, "chart.svg_points_int", al.Ports{
		"rows": al.Records, "time": al.String, "value": al.String, "title": al.String,
		"time_label": al.String, "value_label": al.String, "width": al.Int, "height": al.Int,
	}, al.String, svgPointsInt)
}

func svgPointsInt(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	time, value := in["time"].(string), in["value"].(string)
	title, timeLabel, valueLabel := in["title"].(string), in["time_label"].(string), in["value_label"].(string)
	w, h := in["width"].(int64), in["height"].(int64)
	if len(rows) > svgPointMaxRows || w > 1600 || h > 1200 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 || w < 560 || h < 220 || time == value ||
		!svgBarTextOK(time, 128, 64) || !svgBarTextOK(value, 128, 64) ||
		!svgBarTextOK(title, 192, 64) || !svgBarTextOK(timeLabel, 128, 48) || !svgBarTextOK(valueLabel, 128, 48) {
		return nil, al.Reject(al.Invalid)
	}

	points := make([]chartPoint, 0, len(rows))
	var lo, hi int64
	for i, raw := range rows {
		row := raw.(al.Inputs)
		t, okT := row[time].(int64)
		v, okV := row[value].(int64)
		if !okT || !okV || i != 0 && t <= points[i-1].at {
			return nil, al.Reject(al.Invalid)
		}
		if i == 0 {
			lo, hi = v, v
		}
		lo, hi = min(lo, v), max(hi, v)
		points = append(points, chartPoint{at: t, value: v})
	}

	first, last := points[0].at, points[len(points)-1].at
	right, bottom := w-svgPointPlotRight, h-svgPointPlotBottom
	x := func(t int64) int64 {
		return svgPointPlotLeft + chartIntegerOffset(t, first, last, right-svgPointPlotLeft)
	}
	y := func(v int64) int64 { return bottom - chartIntegerOffset(v, lo, hi, bottom-svgPointPlotTop) }
	format := func(p chartPoint) string {
		return timeLabel + ": " + strconv.FormatInt(p.at, 10) + " · " + valueLabel + ": " + strconv.FormatInt(p.value, 10)
	}
	var out strings.Builder
	text := func(s string) { _ = xml.EscapeText(&out, []byte(s)) }
	caption := func(s string, x, y, font, available int64) {
		fmt.Fprintf(&out, `<text x="%d" y="%d" font-size="%d"`, x, y, font)
		// Keep the label in the canvas for long plain text. In this bounded
		// profile a conservative estimate is one em per rune.
		if int64(utf8.RuneCountInString(s))*font > available {
			fmt.Fprintf(&out, ` textLength="%d" lengthAdjust="spacingAndGlyphs"`, available)
		}
		out.WriteString(">")
		text(s)
		out.WriteString("</text>")
	}

	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img"><title>`, w, h, w, h)
	text(title)
	out.WriteString("</title><desc>Observed points only; no values are inferred between observations.")
	for _, p := range points {
		out.WriteString(" ")
		text(format(p))
		out.WriteString(".")
	}
	out.WriteString(`</desc><rect width="100%" height="100%" fill="#ffffff"/><g font-family="sans-serif" fill="#172334">`)
	caption(title, 12, 28, 18, w-24)
	caption(valueLabel, svgPointPlotLeft, 51, 13, right-svgPointPlotLeft)
	caption(timeLabel, svgPointPlotLeft, h-12, 13, right-svgPointPlotLeft)
	fmt.Fprintf(&out, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#53657a"/><line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#53657a"/>`,
		svgPointPlotLeft, svgPointPlotTop, svgPointPlotLeft, bottom, svgPointPlotLeft, bottom, right, bottom)

	valueTick := func(v int64) {
		fmt.Fprintf(&out, `<text x="%d" y="%d" font-size="12" text-anchor="end">%d</text>`, svgPointPlotLeft-10, y(v)+4, v)
	}
	valueTick(lo)
	if hi != lo {
		valueTick(hi)
	}
	timeTick := func(t int64, anchor string) {
		fmt.Fprintf(&out, `<text x="%d" y="%d" font-size="12" text-anchor="%s">%d</text>`, x(t), bottom+20, anchor, t)
	}
	if first == last {
		timeTick(first, "middle")
	} else {
		timeTick(first, "start")
		timeTick(last, "end")
	}
	for _, p := range points {
		fmt.Fprintf(&out, `<circle cx="%d" cy="%d" r="4" fill="#2165a3"><title>`, x(p.at), y(p.value))
		text(format(p))
		out.WriteString("</title></circle>")
	}
	out.WriteString("</g></svg>")
	return out.String(), nil
}
