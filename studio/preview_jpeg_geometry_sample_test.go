//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	jpeg "github.com/dizelbox-netizen/atomloom/examples/jpeg-orientation-report"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioJPEGGeometrySampleClosedExactAndMetadataFree(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	source, stock := jpeg.Fixture()
	const origin = "http://127.0.0.1:7071"
	post := func(dst, orig, src, inputs, pin string, extra al.Inputs, expect int) al.Inputs {
		t.Helper()
		fields := al.Inputs{"formula": src, "inputs": inputs, "execute": true}
		if pin != "" {
			fields[jpegGeometrySamplePin] = pin
		}
		for k, v := range extra {
			fields[k] = v
		}
		b, _ := json.Marshal(fields)
		req := httptest.NewRequest(http.MethodPost, origin+dst, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if orig != "" {
			req.Header.Set("Origin", orig)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != expect {
			t.Fatalf("want %d got %d: %s", expect, w.Code, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		d := v.(al.Inputs)
		if expect != 200 && (len(d) != 1 || d["error"] == nil) {
			t.Fatal("unexpected denial metadata")
		}
		if strings.Contains(w.Body.String(), "PRIVATE-APP1") {
			t.Fatal("metadata echoed")
		}
		return d
	}
	x, _ := al.Decode([]byte(stock))
	jpeg6, _ := base64.StdEncoding.DecodeString(x.(al.Inputs)["jpeg_base64"].(string))
	// Remove just the stock Exif segment; compressed scan bytes remain identical.
	var base []byte
	base = append(base, jpeg6[:2]...)
	for i := 2; i < len(jpeg6); {
		if jpeg6[i+1] == 0xda {
			base = append(base, jpeg6[i:]...)
			break
		}
		end := i + 2 + int(binary.BigEndian.Uint16(jpeg6[i+2:]))
		if jpeg6[i+1] != 0xe1 || !bytes.HasPrefix(jpeg6[i+4:end], []byte("Exif\x00\x00")) {
			base = append(base, jpeg6[i:end]...)
		}
		i = end
	}
	addOpaque := func(b []byte) []byte {
		opaque := []byte("PRIVATE-APP1")
		marker := []byte{0xff, 0xe1, 0, byte(len(opaque) + 2)}
		return bytes.Join([][]byte{b[:2], marker, opaque, b[2:]}, nil)
	}
	sample := func(b []byte) string {
		raw, _ := json.Marshal(al.Inputs{"jpeg_base64": base64.StdEncoding.EncodeToString(b)})
		return string(raw)
	}
	good := sample(addOpaque(jpeg6))
	for _, test := range []struct {
		input       string
		orientation any
		w, h        int64
	}{
		{good, int64(6), 3, 7}, {sample(addOpaque(base)), nil, 7, 3},
	} {
		d := post("/api/preview", origin, source, test.input, jpegGeometryStockPlan, nil, 200)
		expected := al.Inputs{"orientation": test.orientation, "stored_width": int64(7), "stored_height": int64(3), "display_width": test.w, "display_height": test.h}
		if len(d) != 2 || d["hash"] != jpegGeometryStockPlan || !reflect.DeepEqual(d["geometry"], expected) {
			t.Fatal(d)
		}
	}
	post("/api/preview", origin, source, sample([]byte{255, 216}), jpegGeometryStockPlan, nil, 422)
	post("/api/preview", origin, source, sample([]byte("not a JPEG")), jpegGeometryStockPlan, nil, 422)
	post("/api/preview", origin, source, `{"jpeg_base64":"/9g=\n"}`, jpegGeometryStockPlan, nil, 422)
	post("/api/preview", origin, source, `{"jpeg_base64":"/9g=","jpeg_base64":"/9g="}`, jpegGeometryStockPlan, nil, 422)
	post("/api/preview", origin, source, sample(make([]byte, jpegGeometrySampleMax+1)), jpegGeometryStockPlan, nil, 413)
	atCap := append(append([]byte{}, jpeg6...), make([]byte, jpegGeometrySampleMax-len(jpeg6))...)
	post("/api/preview", origin, source, sample(atCap), jpegGeometryStockPlan, nil, 200)
	post("/api/preview", origin, source, good, strings.Repeat("0", 64), nil, 422)
	post("/api/preview", origin, source+"\n", good, jpegGeometryStockPlan, nil, 422)
	post("/api/preview", origin, source, good, jpegGeometryStockPlan, al.Inputs{"trace": "top_level"}, 400)
	post("/api/preview", origin, source, good, jpegGeometryStockPlan, al.Inputs{"execute": false}, 400)
	post("/api/preview", "", source, good, jpegGeometryStockPlan, nil, 403)
	post("/api/preview-stream", origin, source, good, jpegGeometryStockPlan, nil, 400)
	if d := post("/api/preview", "", source, stock, "", nil, 200); d["graph"] == nil {
		t.Fatal("ordinary preview changed")
	}
}
