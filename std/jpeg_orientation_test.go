package std

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/jpeg"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func jpegOrientTestMarker(marker byte, p []byte) []byte {
	out := []byte{255, marker, 0, 0}
	binary.BigEndian.PutUint16(out[2:], uint16(len(p)+2))
	return append(out, p...)
}
func jpegOrientTestExif(order binary.ByteOrder, values ...uint16) []byte {
	t := make([]byte, 8+2+12*len(values)+4)
	copy(t, "II")
	if order == binary.BigEndian {
		copy(t, "MM")
	}
	order.PutUint16(t[2:], 42)
	order.PutUint32(t[4:], 8)
	order.PutUint16(t[8:], uint16(len(values)))
	for j, v := range values {
		e := t[10+12*j:]
		order.PutUint16(e, 0x112)
		order.PutUint16(e[2:], 3)
		order.PutUint32(e[4:], 1)
		order.PutUint16(e[8:], v)
	}
	return append([]byte("Exif\x00\x00"), t...)
}
func TestJPEGOrientationBoundedProfile(t *testing.T) {
	var plain bytes.Buffer
	if e := jpeg.Encode(&plain, image.NewRGBA(image.Rect(0, 0, 7, 3)), nil); e != nil {
		t.Fatal(e)
	}
	insert := func(markers ...[]byte) []byte {
		p := append([]byte{}, plain.Bytes()[:2]...)
		for _, m := range markers {
			p = append(p, m...)
		}
		return append(p, plain.Bytes()[2:]...)
	}
	run := func(p []byte) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(t.Context(), "image.jpeg_orientation@1.0.0", al.Inputs{"data": base64.StdEncoding.EncodeToString(p)}, al.Limits{})
	}
	require := func(p []byte, o any, w, h int64) {
		t.Helper()
		got, e := run(p)
		want := al.Inputs{"orientation": o, "stored_width": int64(7), "stored_height": int64(3), "display_width": w, "display_height": h}
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e, want)
		}
	}
	opaque := jpegOrientTestMarker(0xe1, []byte("unrelated opaque APP1 fixture"))
	require(insert(opaque), nil, 7, 3)
	require(insert(jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.LittleEndian))), nil, 7, 3)
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for v := uint16(1); v <= 8; v++ {
			w, h := int64(7), int64(3)
			if v >= 5 {
				w, h = h, w
			}
			require(insert(opaque, jpegOrientTestMarker(0xe1, jpegOrientTestExif(order, v))), int64(v), w, h)
		}
	}
	mutate := func(at int, v byte) []byte {
		q := jpegOrientTestExif(binary.LittleEndian, 6)
		q[at] = v
		return jpegOrientTestMarker(0xe1, q)
	}
	valid := jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.BigEndian, 6))
	broken := [][]byte{
		insert(valid, valid), insert(jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.LittleEndian, 6, 6))),
		insert(jpegOrientTestMarker(0xe1, []byte("Exif\x00bad"))),
		insert(mutate(10, 7)), insert(mutate(10, 255)), insert(mutate(18, 4)), insert(mutate(20, 2)), insert(mutate(24, 9)),
		insert([]byte{255, 225, 255, 255, 1}),
	}
	for _, p := range broken {
		if got, e := run(p); got != nil || al.CodeOf(e) != al.Invalid {
			t.Fatal(got, e)
		}
	}
	var repeated [][]byte
	for j := 0; j < 257; j++ {
		repeated = append(repeated, opaque)
	}
	if got, e := run(insert(repeated...)); got != nil || al.CodeOf(e) != al.Limit {
		t.Fatal(got, e)
	}
}
