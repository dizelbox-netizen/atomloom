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

func TestSavedPCDNiftiDDS(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	cloud := al.Inputs{"width": int64(1), "height": int64(1), "points": []any{al.Inputs{"x": int64(-2147483648), "y": int64(0), "z": int64(2147483647)}}}
	text := "VERSION .7\nFIELDS x y z\nSIZE 4 4 4\nTYPE I I I\nCOUNT 1 1 1\nWIDTH 1\nHEIGHT 1\nVIEWPOINT 0 0 0 1 0 0 0\nPOINTS 1\nDATA ascii\n-2147483648 0 2147483647\n"
	le := binary.LittleEndian
	nii := make([]byte, 356)
	le.PutUint32(nii, 348)
	for i, v := range map[int]uint16{40: 3, 42: 2, 44: 1, 46: 1, 48: 1, 50: 1, 52: 1, 54: 1, 70: 4, 72: 16} {
		le.PutUint16(nii[i:], v)
	}
	for i := 76; i <= 104; i += 4 {
		le.PutUint32(nii[i:], math.Float32bits(1))
	}
	le.PutUint32(nii[108:], math.Float32bits(352))
	le.PutUint32(nii[112:], math.Float32bits(1))
	copy(nii[344:], "n+1\x00")
	le.PutUint16(nii[352:], 0x8000)
	le.PutUint16(nii[354:], 0x7fff)
	volume := al.Inputs{"nx": int64(2), "ny": int64(1), "nz": int64(1), "datatype": int64(4), "values": []any{int64(-32768), int64(32767)}}
	dds := make([]byte, 132)
	copy(dds, "DDS ")
	for i, v := range map[int]uint32{4: 124, 8: 0x100f, 12: 1, 16: 1, 20: 4, 76: 32, 80: 0x41, 88: 32, 92: 0xff, 96: 0xff00, 100: 0xff0000, 104: 0xff000000, 108: 0x1000} {
		le.PutUint32(dds[i:], v)
	}
	copy(dds[128:], []byte{1, 2, 3, 4})
	image := al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQIDBA=="}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedPCDRead, al.Inputs{"text": text}, cloud, al.Inputs{"text": text + "1 2 3\n"}},
		{savedPCDWrite, al.Inputs{"cloud": cloud}, text, al.Inputs{"cloud": al.Inputs{}}},
		{savedNiftiRead, al.Inputs{"data": b64(nii)}, volume, al.Inputs{"data": b64(nii[:355])}},
		{savedNiftiWrite, al.Inputs{"volume": volume}, b64(nii), al.Inputs{"volume": al.Inputs{"nx": int64(1), "ny": int64(1), "nz": int64(1), "datatype": int64(2), "values": []any{int64(-1)}}}},
		{savedDDSRead, al.Inputs{"data": b64(dds)}, image, al.Inputs{"data": b64(dds[:131])}},
		{savedDDSWrite, al.Inputs{"image": image}, b64(dds), al.Inputs{"image": al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "QQ=="}}},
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
