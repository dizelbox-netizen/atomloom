package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedGISVolume(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	grid := al.Inputs{"ncols": int64(2), "nrows": int64(1), "xllcorner": int64(-1), "yllcorner": int64(2), "cellsize": int64(3), "nodata_value": int64(-9999), "values": []any{int64(-9999), int64(12)}}
	text := "ncols 2\nnrows 1\nxllcorner -1\nyllcorner 2\ncellsize 3\nNODATA_value -9999\n-9999 12\n"
	shp := make([]byte, 128)
	be, le := binary.BigEndian, binary.LittleEndian
	be.PutUint32(shp, 9994)
	be.PutUint32(shp[24:], 64)
	le.PutUint32(shp[28:], 1000)
	le.PutUint32(shp[32:], 1)
	be.PutUint32(shp[100:], 1)
	be.PutUint32(shp[104:], 10)
	le.PutUint32(shp[108:], 1)
	for _, i := range []int{36, 52, 112} {
		le.PutUint64(shp[i:], math.Float64bits(-1))
	}
	for _, i := range []int{44, 60, 120} {
		le.PutUint64(shp[i:], math.Float64bits(2))
	}
	points := []any{al.Inputs{"x": int64(-1), "y": int64(2)}}
	mrc := make([]byte, 1026)
	for i, v := range map[int]uint32{0: 2, 4: 1, 8: 1, 28: 2, 32: 1, 36: 1, 64: 1, 68: 2, 72: 3, 88: 1, 108: 20140} {
		le.PutUint32(mrc[i:], v)
	}
	for i, v := range map[int]float32{40: 2, 44: 1, 48: 1, 52: 90, 56: 90, 60: 90, 76: 1, 84: -1, 216: -1} {
		le.PutUint32(mrc[i:], math.Float32bits(v))
	}
	copy(mrc[208:], "MAP DA\x00\x00")
	mrc[1024], mrc[1025] = 128, 127
	volume := al.Inputs{"nx": int64(2), "ny": int64(1), "nz": int64(1), "mode": int64(0), "values": []any{int64(-128), int64(127)}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedESRIGridRead, al.Inputs{"text": text}, grid, al.Inputs{"text": text + "1\n"}},
		{savedESRIGridWrite, al.Inputs{"grid": grid}, text, al.Inputs{"grid": al.Inputs{}}},
		{savedSHPPointRead, al.Inputs{"data": b64(shp)}, points, al.Inputs{"data": b64(shp[:127])}},
		{savedSHPPointWrite, al.Inputs{"records": points}, b64(shp), al.Inputs{"records": []any{al.Inputs{"x": int64(9007199254740992), "y": int64(0)}}}},
		{savedMRCRead, al.Inputs{"data": b64(mrc)}, volume, al.Inputs{"data": b64(mrc[:1025])}},
		{savedMRCWrite, al.Inputs{"volume": volume}, b64(mrc), al.Inputs{"volume": al.Inputs{"nx": int64(1), "ny": int64(1), "nz": int64(1), "mode": int64(0), "values": []any{int64(128)}}}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, bad := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(ctx, tc.in); e == nil || v != nil {
			t.Fatal("cancel accepted")
		}
	}
}
