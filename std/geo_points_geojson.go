package std

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	geoPointJSONBytes   = 64 << 10
	geoPointMaxFeatures = 128
)

func registerGeoPointsJSON(r *al.Registry) error {
	if err := add(r, "geo.decode_points_geojson_e6", al.Ports{"text": al.String}, al.Records, decodeGeoPointsJSON); err != nil {
		return err
	}
	return add(r, "geo.encode_points_geojson_e6", al.Ports{"rows": al.Records}, al.String, encodeGeoPointsJSON)
}

func geoPointFeatureID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i, c := range []byte(id) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if i == 0 || (c != '.' && c != '_' && c != ':' && c != '-') {
			return false
		}
	}
	return true
}

func geoPointsObject(d *json.Decoder, names []string, read func(int) error) error {
	if !geoJSONDelim(d, '{') {
		return al.Reject(al.Invalid)
	}
	var seen uint
	for d.More() {
		key, e := d.Token()
		if e != nil {
			return al.Reject(al.Invalid)
		}
		i := -1
		for j, name := range names {
			if key == name {
				i = j
				break
			}
		}
		if i < 0 || seen&(1<<i) != 0 {
			return al.Reject(al.Invalid)
		}
		if err := read(i); err != nil {
			return err
		}
		seen |= 1 << i
	}
	if seen != (1<<len(names))-1 || !geoJSONDelim(d, '}') {
		return al.Reject(al.Invalid)
	}
	return nil
}
func geoPointsType(d *json.Decoder, want string) error {
	if t, err := d.Token(); err != nil || t != want {
		return al.Reject(al.Invalid)
	}
	return nil
}
func geoPointsGeometry(d *json.Decoder) (housePoint, error) {
	var point housePoint
	err := geoPointsObject(d, []string{"type", "coordinates"}, func(i int) error {
		if i == 0 {
			return geoPointsType(d, "Point")
		}
		if !geoJSONDelim(d, '[') {
			return al.Reject(al.Invalid)
		}
		x, xok := geoJSONE6(d)
		y, yok := geoJSONE6(d)
		p, valid := houseReadPoint(x, y)
		if !xok || !yok || !valid || !geoJSONDelim(d, ']') {
			return al.Reject(al.Invalid)
		}
		point = p
		return nil
	})
	return point, err
}
func geoPointsFeature(d *json.Decoder) (al.Inputs, error) {
	var id string
	var point housePoint
	var properties any
	err := geoPointsObject(d, []string{"type", "id", "geometry", "properties"}, func(i int) error {
		switch i {
		case 0:
			return geoPointsType(d, "Feature")
		case 1:
			t, e := d.Token()
			s, ok := t.(string)
			if e != nil || !ok || !geoPointFeatureID(s) {
				return al.Reject(al.Invalid)
			}
			id = s
		case 2:
			p, e := geoPointsGeometry(d)
			if e != nil {
				return e
			}
			point = p
		case 3:
			t, e := d.Token()
			if e != nil {
				return al.Reject(al.Invalid)
			}
			if t == nil {
				return nil
			}
			if t != json.Delim('{') || !geoJSONDelim(d, '}') {
				return al.Reject(al.Invalid)
			}
			properties = al.Inputs{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return al.Inputs{"id": id, "lon_e6": point.x, "lat_e6": point.y, "properties": properties}, nil
}
func decodeGeoPointsJSON(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > geoPointJSONBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	rows := []any{}
	err := geoPointsObject(d, []string{"type", "features"}, func(i int) error {
		if i == 0 {
			return geoPointsType(d, "FeatureCollection")
		}
		if !geoJSONDelim(d, '[') {
			return al.Reject(al.Invalid)
		}
		seen := map[string]bool{}
		for d.More() {
			if len(rows) >= geoPointMaxFeatures {
				return al.Reject(al.Limit)
			}
			row, err := geoPointsFeature(d)
			if err != nil {
				return err
			}
			id := row["id"].(string)
			if seen[id] {
				return al.Reject(al.Conflict)
			}
			seen[id] = true
			rows = append(rows, row)
		}
		if !geoJSONDelim(d, ']') {
			return al.Reject(al.Invalid)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	return rows, nil
}

func encodeGeoPointsJSON(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > geoPointMaxFeatures {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	var out strings.Builder
	out.WriteString(`{"type":"FeatureCollection","features":[`)
	for j, item := range rows {
		row, ok := item.(al.Inputs)
		if !ok || len(row) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, ok := row["id"].(string)
		point, valid := houseReadPoint(row["lon_e6"], row["lat_e6"])
		props, got := row["properties"]
		if !ok || !geoPointFeatureID(id) || !valid || !got {
			return nil, al.Reject(al.Invalid)
		}
		if props != nil {
			o, ok := props.(al.Inputs)
			if !ok || o == nil || len(o) != 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		if j > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"type":"Feature","id":"`)
		out.WriteString(id) // The validated ASCII alphabet needs no JSON escaping.
		out.WriteString(`","geometry":{"type":"Point","coordinates":[`)
		appendGeoJSONE6(&out, point.x)
		out.WriteByte(',')
		appendGeoJSONE6(&out, point.y)
		out.WriteString(`]},"properties":`)
		if props == nil {
			out.WriteString("null")
		} else {
			out.WriteString("{}")
		}
		out.WriteByte('}')
		if out.Len()+2 > geoPointJSONBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	out.WriteString("]}")
	return out.String(), nil
}
