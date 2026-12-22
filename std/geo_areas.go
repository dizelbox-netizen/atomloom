package std

import (
	"encoding/json"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	geoAreasMaxAreas    = 16
	geoAreasMaxHoles    = 16
	geoAreasMaxVertices = 256
	geoAreasMaxRows     = 4096
	geoAreasMaxOutput   = 1 << 20
)

type geoArea struct {
	id    string
	outer []housePoint
	holes [][]housePoint
}

func registerGeoAreas(r *al.Registry) error {
	return add(r, "geo.classify_areas_e6", al.Ports{"rows": al.Records, "areas": al.Records}, al.Records, classifyGeoAreas)
}

func geoRingsTouch(a, b []housePoint) bool {
	for i, p := range a {
		q := a[(i+1)%len(a)]
		for j, u := range b {
			if houseIntersects(p, q, u, b[(j+1)%len(b)]) {
				return true
			}
		}
	}
	return false
}

func parseGeoAreas(raw []any) ([]geoArea, error) {
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > geoAreasMaxAreas {
		return nil, al.Reject(al.Limit)
	}
	left := geoAreasMaxVertices
	ring := func(points []any) ([]housePoint, error) {
		if len(points) > left || len(points) > 64 {
			return nil, al.Reject(al.Limit)
		}
		left -= len(points)
		// The shared simple-ring parser also rejects longitude spans at least
		// 180 degrees (no antimeridian or global projection interpretation).
		p, _, e := housePolygon(points)
		return p, e
	}
	areas := make([]geoArea, 0, len(raw))
	seen := map[string]bool{}
	for _, entry := range raw {
		value := entry.(al.Inputs)
		id, hasID := value["id"].(string)
		outer, hasOuter := value["outer"].([]any)
		holes, hasHoles := value["holes"].([]any)
		if len(value) != 3 || !hasID || id == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 || seen[id] || !hasOuter || !hasHoles {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > 128 || len(holes) > geoAreasMaxHoles {
			return nil, al.Reject(al.Limit)
		}
		seen[id] = true
		out, e := ring(outer)
		if e != nil {
			return nil, e
		}
		a := geoArea{id: id, outer: out, holes: make([][]housePoint, 0, len(holes))}
		for _, rawHole := range holes {
			points, ok := rawHole.([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			hole, e := ring(points)
			if e != nil {
				return nil, e
			}
			// For disjoint simple boundaries one interior witness is enough:
			// a hole cannot leave the outer interior without crossing the ring.
			if !houseInside(out, hole[0]) || geoRingsTouch(out, hole) {
				return nil, al.Reject(al.Invalid)
			}
			for _, other := range a.holes {
				if geoRingsTouch(hole, other) || houseInside(hole, other[0]) || houseInside(other, hole[0]) {
					return nil, al.Reject(al.Invalid)
				}
			}
			a.holes = append(a.holes, hole)
		}
		areas = append(areas, a)
	}
	return areas, nil
}

func classifyGeoAreas(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > geoAreasMaxRows {
		return nil, al.Reject(al.Limit)
	}
	areas, e := parseGeoAreas(in["areas"].([]any))
	if e != nil {
		return nil, e
	}
	points := make([]housePoint, 0, len(rows))
	for _, value := range rows {
		row := value.(al.Inputs)
		p, ok := houseReadPoint(row["lon_e6"], row["lat_e6"])
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		points = append(points, p)
	}
	result := make([]any, 0, len(rows))
	size := 2
	for i, p := range points {
		matches, excluded := []string{}, []string{}
		for _, a := range areas {
			if !houseInside(a.outer, p) {
				continue
			}
			blocked := false
			for _, h := range a.holes {
				if houseInside(h, p) {
					blocked = true
					break
				}
			}
			if blocked {
				excluded = append(excluded, a.id)
			} else {
				matches = append(matches, a.id)
			}
		}
		entry := al.Inputs{"row": rows[i], "matched_areas": matches, "excluded_by_holes": excluded}
		raw, e := json.Marshal(entry)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(raw)
		if i > 0 {
			size++
		}
		if size > geoAreasMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		result = append(result, entry)
	}
	return result, nil
}
