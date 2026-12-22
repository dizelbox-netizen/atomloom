package std

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const geoPolygonJSONBytes = 32 << 10
const geoRingMaxPositions = 65

func registerGeoPolygonJSON(r *al.Registry) error {
	if err := add(r, "geo.decode_polygon_geojson_e6", al.Ports{"text": al.String}, al.Array, decodeGeoPolygonJSON); err != nil {
		return err
	}
	return add(r, "geo.encode_polygon_geojson_e6", al.Ports{"polygon": al.Array}, al.String, encodeGeoPolygonJSON)
}

func geoJSONDelim(d *json.Decoder, want json.Delim) bool {
	t, e := d.Token()
	return e == nil && t == want
}

// json.Number preserves the original decimal token instead of a float.
func geoJSONE6(d *json.Decoder) (int64, bool) {
	t, e := d.Token()
	n, ok := t.(json.Number)
	if e != nil || !ok || len(n) > 11 {
		return 0, false
	} // -180.123456 fits, then range is checked separately
	s := string(n)
	negative := s[0] == '-'
	if negative {
		s = s[1:]
	}
	w, f, frac := strings.Cut(s, ".")
	if len(w) < 1 || len(w) > 3 || len(f) > 6 || frac && len(f) == 0 {
		return 0, false
	}
	var v int64
	for _, part := range []string{w, f} {
		for _, c := range []byte(part) {
			if c < '0' || c > '9' {
				return 0, false
			}
			v = v*10 + int64(c-'0')
		}
	}
	for j := len(f); j < 6; j++ {
		v *= 10
	}
	if negative {
		v = -v
	}
	return v, true
}

func geoJSONRing(d *json.Decoder) ([]any, error) {
	if !geoJSONDelim(d, '[') || !geoJSONDelim(d, '[') {
		return nil, al.Reject(al.Invalid)
	}
	rows := make([]any, 0, geoRingMaxPositions)
	var first, last housePoint
	for d.More() {
		if len(rows) >= geoRingMaxPositions {
			return nil, al.Reject(al.Limit)
		}
		if !geoJSONDelim(d, '[') {
			return nil, al.Reject(al.Invalid)
		}
		x, xok := geoJSONE6(d)
		y, yok := geoJSONE6(d)
		point, valid := houseReadPoint(x, y)
		if !xok || !yok || !valid || !geoJSONDelim(d, ']') {
			return nil, al.Reject(al.Invalid)
		}
		if len(rows) == 0 {
			first = point
		}
		last = point
		rows = append(rows, al.Inputs{"lon_e6": x, "lat_e6": y})
	}
	if len(rows) < 4 || first != last || !geoJSONDelim(d, ']') || !geoJSONDelim(d, ']') {
		return nil, al.Reject(al.Invalid)
	}
	// Do not retain the closure vertex as part of the reusable polygon.
	rows[len(rows)-1] = nil
	return rows[:len(rows)-1], nil
}

func decodeGeoPolygonJSON(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > geoPolygonJSONBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if !geoJSONDelim(d, '{') {
		return nil, al.Reject(al.Invalid)
	}
	var hasType, hasCoordinates bool
	var rows []any
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		switch key {
		case "type":
			if hasType {
				return nil, al.Reject(al.Invalid)
			}
			t, err := d.Token()
			if err != nil || t != "Polygon" {
				return nil, al.Reject(al.Invalid)
			}
			hasType = true
		case "coordinates":
			if hasCoordinates {
				return nil, al.Reject(al.Invalid)
			}
			rows, err = geoJSONRing(d)
			if err != nil {
				return nil, err
			}
			hasCoordinates = true
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if !hasType || !hasCoordinates || !geoJSONDelim(d, '}') {
		return nil, al.Reject(al.Invalid)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	if _, err := geoJSONPolygon(rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func geoJSONPolygon(rows []any) ([]housePoint, error) {
	// Reuse the filter's geometry validation without changing its public
	// acceptance or the scoped property registry's exact digest bytes.
	points, _, err := housePolygon(rows)
	if err != nil {
		return nil, err
	}
	var twiceArea int64
	for j, a := range points {
		if a.y == -90_000_000 || a.y == 90_000_000 {
			return nil, al.Reject(al.Invalid)
		}
		b := points[(j+1)%len(points)]
		// |term| <= 2*180e6*90e6; the sum of 64 fits int64.
		twiceArea += a.x*b.y - b.x*a.y
	}
	if twiceArea <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return points, nil
}

func appendGeoJSONE6(out *strings.Builder, v int64) {
	if v < 0 {
		out.WriteByte('-')
		v = -v
	}
	out.WriteString(strconv.FormatInt(v/1_000_000, 10))
	out.WriteByte('.')
	fraction := strconv.FormatInt(v%1_000_000, 10)
	out.WriteString("000000"[:6-len(fraction)])
	out.WriteString(fraction)
}
func encodeGeoPolygonJSON(in al.Inputs) (any, error) {
	points, err := geoJSONPolygon(in["polygon"].([]any))
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	// Max 65 positions * 26 bytes plus a fixed envelope, below input cap.
	out.WriteString(`{"type":"Polygon","coordinates":[[`)
	for j := 0; j <= len(points); j++ {
		if j > 0 {
			out.WriteByte(',')
		}
		p := points[j%len(points)]
		out.WriteByte('[')
		appendGeoJSONE6(&out, p.x)
		out.WriteByte(',')
		appendGeoJSONE6(&out, p.y)
		out.WriteByte(']')
	}
	out.WriteString("]]}")
	return out.String(), nil
}
