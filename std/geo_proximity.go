package std

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	longitudeTurnE6     = 360000000
	maxGeoProximityRows = 4096
	sphereRadiusMeters  = 6371000
)

func registerGeoProximity(r *al.Registry) error {
	if e := add(r, "geo.great_circle_m_e6", al.Ports{"first": al.Object, "second": al.Object}, al.Int, geoGreatCircle); e != nil {
		return e
	}
	return add(r, "geo.cross_source_pairs_e6", al.Ports{"rows": al.Records, "lon_tolerance_e6": al.Int, "lat_tolerance_e6": al.Int}, al.Records, geoCrossSourcePairs)
}

func geoAbs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func geoLonDiff(a, b int64) int64 {
	d := geoAbs(a - b)
	return min(d, longitudeTurnE6-d)
}

func geoGreatCircle(in al.Inputs) (any, error) {
	read := func(obj al.Inputs) (housePoint, bool) {
		if len(obj) != 2 {
			return housePoint{}, false
		}
		return houseReadPoint(obj["lon_e6"], obj["lat_e6"])
	}
	a, ok := read(in["first"].(al.Inputs))
	b, bOK := read(in["second"].(al.Inputs))
	if !ok || !bOK {
		return nil, al.Reject(al.Invalid)
	}

	const radians = math.Pi / 180000000
	latA, latB := float64(a.y)*radians, float64(b.y)*radians
	dLon := float64(geoLonDiff(a.x, b.x)) * radians
	// The vector cross/dot form stays defined at antipodal points.
	sinA, cosA := math.Sincos(latA)
	sinB, cosB := math.Sincos(latB)
	sinLon, cosLon := math.Sincos(dLon)
	cross := math.Hypot(cosB*sinLon, cosA*sinB-sinA*cosB*cosLon)
	dot := sinA*sinB + cosA*cosB*cosLon
	return int64(math.Round(sphereRadiusMeters * math.Atan2(cross, dot))), nil
}

type proximityHint struct {
	id, source string
	point      housePoint
}

func geoCrossSourcePairs(in al.Inputs) (any, error) {
	lon := in["lon_tolerance_e6"].(int64)
	lat := in["lat_tolerance_e6"].(int64)
	if lon < 0 || lon > 180000000 || lat < 0 || lat > 180000000 {
		return nil, al.Reject(al.Invalid)
	}
	rows := in["rows"].([]any)
	if len(rows) > maxGeoProximityRows {
		return nil, al.Reject(al.Limit)
	}
	groups := map[string][]proximityHint{}
	ids := map[string]bool{}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		id, idOK := row["id"].(string)
		source, sourceOK := row["source"].(string)
		group, groupOK := row["group"].(string)
		point, pointOK := houseReadPoint(row["lon_e6"], row["lat_e6"])
		if len(row) != 5 || !idOK || !sourceOK || !groupOK || !pointOK || id == "" || source == "" || group == "" ||
			len(id) > 128 || len(source) > 128 || len(group) > 256 {
			return nil, al.Reject(al.Invalid)
		}
		if ids[id] {
			return nil, al.Reject(al.Conflict)
		}
		ids[id] = true
		groups[group] = append(groups[group], proximityHint{id, source, point})
	}
	out := []any{}
	outputBytes := 2
	for _, group := range groups {
		if len(group) != 2 {
			continue
		}
		a, b := group[0], group[1]
		if a.source == b.source || geoLonDiff(a.point.x, b.point.x) > lon || geoAbs(a.point.y-b.point.y) > lat {
			continue
		}
		first, second := min(a.id, b.id), max(a.id, b.id)
		row := al.Inputs{"first": first, "second": second}
		wire, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		outputBytes += len(wire) + 1
		if outputBytes > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b any) int {
		return cmp.Compare(a.(al.Inputs)["first"].(string), b.(al.Inputs)["first"].(string))
	})
	return out, nil
}
