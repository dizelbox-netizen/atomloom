package std_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestGeoJSONPointsClosedReview(t *testing.T) {
	const decode = "geo.decode_points_geojson_e6@1.0.0"
	const encode = "geo.encode_points_geojson_e6@1.0.0"
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	var names []string
	for _, spec := range c.Atoms.Catalog() {
		if strings.HasSuffix(spec.Name, "_points_geojson_e6") {
			names = append(names, spec.Name+"@"+spec.Version)
		}
	}
	if !reflect.DeepEqual(names, []string{decode, encode}) {
		t.Fatal("review native Point codec roster", names)
	}
	const start = `{"features":[`
	const end = `],"type":"FeatureCollection"}`
	const first = `{"properties":{},"id":"00042","geometry":{"coordinates":[-179.999999,90],"type":"Point"},"type":"Feature"}`
	const second = `{"type":"Feature","geometry":{"type":"Point","coordinates":[180,-90]},"properties":null,"id":"Ab-3"}`
	const third = `{"type":"Feature","geometry":{"type":"Point","coordinates":[-0.0,0.000001]},"properties":null,"id":"ab-3"}`
	raw := start + first + "," + second + "," + third + end
	p := func(id string, x, y int64, props any) al.Inputs {
		return al.Inputs{"id": id, "lon_e6": x, "lat_e6": y, "properties": props}
	}
	want := []any{p("00042", -179999999, 90000000, al.Inputs{}), p("Ab-3", 180000000, -90000000, nil), p("ab-3", 0, 1, nil)}
	out, err := c.Invoke(t.Context(), decode, al.Inputs{"text": raw}, al.Limits{})
	if err != nil || !reflect.DeepEqual(out, want) {
		t.Fatal("independent Point fixture mismatched", out, err)
	}
	text, err := c.Invoke(t.Context(), encode, al.Inputs{"rows": want}, al.Limits{})
	const expected = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"00042","geometry":{"type":"Point","coordinates":[-179.999999,90.000000]},"properties":{}},{"type":"Feature","id":"Ab-3","geometry":{"type":"Point","coordinates":[180.000000,-90.000000]},"properties":null},{"type":"Feature","id":"ab-3","geometry":{"type":"Point","coordinates":[0.000000,0.000001]},"properties":null}]}`
	if err != nil || text != expected {
		t.Fatal("deterministic export mismatched", text, err)
	}
	round, err := c.Invoke(t.Context(), decode, al.Inputs{"text": text}, al.Limits{})
	if err != nil || !reflect.DeepEqual(round, want) {
		t.Fatal("exact inverse mismatched", err)
	}
	empty, err := c.Invoke(t.Context(), decode, al.Inputs{"text": start + end}, al.Limits{})
	if err != nil || !reflect.DeepEqual(empty, []any{}) {
		t.Fatal("empty FeatureCollection not preserved", err)
	}
	emptyOut, err := c.Invoke(t.Context(), encode, al.Inputs{"rows": empty}, al.Limits{})
	if err != nil || emptyOut != `{"type":"FeatureCollection","features":[]}` {
		t.Fatal("empty FeatureCollection export", err)
	}
	for _, tc := range []struct {
		name, raw string
		code      al.Code
	}{
		{"duplicate ID", start + first + "," + first + end, al.Conflict},
		{"duplicate key", start + strings.Replace(first, `"properties":{}`, `"properties":{},"propertie\u0073":null`, 1) + end, al.Invalid},
		{"missing prop", start + strings.Replace(first, `"properties":{},`, "", 1) + end, al.Invalid},
		{"nonempty prop", start + strings.Replace(first, `"properties":{}`, `"properties":{"data":"never-echo"}`, 1) + end, al.Invalid},
		{"unexpected optional key", start + strings.Replace(first, `"properties":{}`, `"properties":{},"extra":"never-echo"`, 1) + end, al.Invalid},
		{"numeric ID", start + strings.Replace(first, `"00042"`, "42", 1) + end, al.Invalid},
		{"ID whitespace", start + strings.Replace(first, "00042", " A", 1) + end, al.Invalid},
		{"too precise", start + strings.Replace(first, "-179.999999", "-179.9999990", 1) + end, al.Invalid},
		{"exponent", start + strings.Replace(first, "-179.999999", "-179e0", 1) + end, al.Invalid},
		{"out of range", start + strings.Replace(first, "90]", "90.000001]", 1) + end, al.Invalid},
		{"altitude", start + strings.Replace(first, "90]", "90,1]", 1) + end, al.Invalid},
		{"empty geometry", start + strings.Replace(first, "[-179.999999,90]", "[]", 1) + end, al.Invalid},
		{"null geometry", start + strings.Replace(first, `{"coordinates":[-179.999999,90],"type":"Point"}`, "null", 1) + end, al.Invalid},
		{"trailing", raw + "{}", al.Invalid},
		{"byte cap", strings.Repeat(" ", geoPointTestBytes+1), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := c.Invoke(t.Context(), decode, al.Inputs{"text": tc.raw}, al.Limits{})
			if result != nil || !al.Is(err, tc.code) || strings.Contains(err.Error(), "never-echo") {
				t.Fatal("wrong redacted refusal", err)
			}
		})
	}
	many := make([]any, 0, 129)
	for i := 0; i < 129; i++ {
		many = append(many, p("p"+strconv.Itoa(i), 1, 2, nil))
	}
	maxText, err := c.Invoke(t.Context(), encode, al.Inputs{"rows": many[:128]}, al.Limits{})
	if err != nil {
		t.Fatal("exact maximum point count not accepted", err)
	}
	atLimit, err := c.Invoke(t.Context(), decode, al.Inputs{"text": maxText}, al.Limits{})
	if err != nil || !reflect.DeepEqual(atLimit, many[:128]) {
		t.Fatal("decode maximum point count", err)
	}
	over := strings.TrimSuffix(maxText.(string), "]}") + "," + strings.Replace(first, "00042", "overflow", 1) + "]}"
	if out, err := c.Invoke(t.Context(), decode, al.Inputs{"text": over}, al.Limits{}); out != nil || !al.Is(err, al.Limit) {
		t.Fatal("decode point count limit not enforced", err)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{want[0], want[0]}, al.Conflict},
		{[]any{p("é", 1, 2, nil)}, al.Invalid},
		{[]any{p("safe", 1, 2, al.Inputs{"data": "never-echo"})}, al.Invalid},
		{[]any{al.Inputs{"id": "safe", "lat_e6": int64(2), "lon_e6": int64(1), "extra": nil}}, al.Invalid},
		{many, al.Limit},
	} {
		result, err := c.Invoke(t.Context(), encode, al.Inputs{"rows": tc.rows}, al.Limits{})
		if result != nil || !al.Is(err, tc.code) || strings.Contains(err.Error(), "never-echo") {
			t.Fatal("unsafe export refusal", err)
		}
	}
}

const geoPointTestBytes = 64 << 10
