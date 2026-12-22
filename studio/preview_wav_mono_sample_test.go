//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	mono "github.com/dizelbox-netizen/atomloom/examples/mono-pcm16-summary"
	"github.com/dizelbox-netizen/atomloom/std"
)

func studioSampleWAV(size int, channels, codec uint16) []byte {
	b := make([]byte, size)
	copy(b[:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(size-8))
	copy(b[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], codec)
	binary.LittleEndian.PutUint16(b[22:24], channels)
	binary.LittleEndian.PutUint32(b[24:28], 8000)
	binary.LittleEndian.PutUint32(b[28:32], uint32(channels)*16000)
	binary.LittleEndian.PutUint16(b[32:34], channels*2)
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:40], "data")
	binary.LittleEndian.PutUint32(b[40:44], uint32(size-44))
	return b
}

func TestStudioWAVMonoSampleExactInclusiveBoundAndDenials(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	source, stock := mono.Fixture()
	p, bundle, err := wb.compilePreviewDocument(source)
	if err != nil || bundle {
		t.Fatal(err)
	}
	capFixture := studioSampleWAV(wavMonoSampleMax, 1, 1)
	binary.LittleEndian.PutUint16(capFixture[44:46], 0x8000)
	binary.LittleEndian.PutUint16(capFixture[len(capFixture)-2:], 0x7fff)
	sample := func(b []byte) string {
		raw, _ := json.Marshal(al.Inputs{"data": base64.StdEncoding.EncodeToString(b)})
		return string(raw)
	}
	post := func(dst, origin, source, inputs string, pin any, extras al.Inputs, status int) al.Inputs {
		t.Helper()
		fields := al.Inputs{"formula": source, "inputs": inputs, "execute": true}
		if pin != nil {
			fields[wavMonoSamplePin] = pin
		}
		for k, v := range extras {
			fields[k] = v
		}
		body, _ := json.Marshal(fields)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+dst, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d want %d (%s)", w.Code, status, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		d := v.(al.Inputs)
		if status != 200 && (len(d) != 1 || d["error"] == nil) {
			t.Fatal("denial returned unexpected metadata")
		}
		return d
	}
	const origin = "http://127.0.0.1:7071"
	d := post("/api/preview", origin, source, sample(capFixture), p.Hash(), nil, 200)
	out, e := al.Decode([]byte(d["outputs"].(string)))
	if e != nil {
		t.Fatal(e)
	}
	metrics := out.(al.Inputs)["metrics"].(al.Inputs)
	if metrics["sample_count"] != int64((wavMonoSampleMax-44)/2) || metrics["peak_abs"] != int64(32768) ||
		metrics["sample_sum"] != int64(-1) || metrics["negative_full_scale_count"] != int64(1) ||
		metrics["positive_full_scale_count"] != int64(1) {
		t.Fatal(metrics)
	}
	post("/api/preview", origin, source, sample(studioSampleWAV(wavMonoSampleMax+2, 1, 1)), p.Hash(), nil, 413)
	post("/api/preview", origin, source, sample(studioSampleWAV(48, 2, 1)), p.Hash(), nil, 422)
	post("/api/preview", origin, source, sample(studioSampleWAV(48, 1, 3)), p.Hash(), nil, 422)
	post("/api/preview", origin, source, "{\"data\":\"aGVs\r\nbG8=\"}", p.Hash(), nil, 422)
	post("/api/preview", origin, source+"\n", stock, p.Hash(), nil, 422)
	post("/api/preview", origin, source, stock, strings.Repeat("0", 64), nil, 422)
	post("/api/preview-stream", origin, source, stock, p.Hash(), nil, 400)
	post("/api/preview", "", source, stock, p.Hash(), nil, 403)
	post("/api/preview", origin, source, stock, p.Hash(), al.Inputs{"trace": "top_level"}, 400)
	post("/api/preview", "", source, stock, nil, nil, 200)
}
