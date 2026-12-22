//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	pngpixelregression "github.com/dizelbox-netizen/atomloom/examples/png-pixel-regression"
	"github.com/dizelbox-netizen/atomloom/std"
)

// Write independent RGBA8 samples without using image/png's encoder.
func ownedPNGPairFixture(t *testing.T, changed bool) []byte {
	t.Helper()
	const width, height = 4, 3
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(tag string, data []byte) {
		b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
		p := append([]byte(tag), data...)
		b.Write(p)
		b.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(p)))
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr, width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8], ihdr[9] = 8, 6
	chunk("IHDR", ihdr)
	raw := make([]byte, height*(1+4*width))
	if changed {
		raw[1+4] = 97                    // RGB change at (1,0), despite zero alpha.
		raw[2*(1+4*width)+1+4*3+3] = 255 // alpha change at (3,2).
	}
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	chunk("IDAT", compressed.Bytes())
	chunk("IEND", nil)
	return b.Bytes()
}

func pngPairPost(t *testing.T, wb *local, ctx context.Context, path string, payload al.Inputs, origins []string, status int) al.Inputs {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(b)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	for _, origin := range origins {
		r.Header.Add("Origin", origin)
	}
	w := httptest.NewRecorder()
	wb.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d want=%d body=%.350s", w.Code, status, w.Body.String())
	}
	decoded, err := al.Decode(w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return decoded.(al.Inputs)
}

func TestStudioPNGPairSampleNativeAndOrdinaryPreview(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	src, stock := pngpixelregression.Fixture()
	ctx := context.Background()
	okOrigin := []string{"http://127.0.0.1:7071"}
	inspection := pngPairPost(t, &wb, ctx, "/api/preview", al.Inputs{
		"formula": src, "inputs": "", "execute": false, "contract": true,
	}, okOrigin, 200)
	if inspection["outputs"] != nil || inspection["contract_json"] == nil {
		t.Fatal("inspect must not execute the reviewed formula")
	}
	ordinary := pngPairPost(t, &wb, ctx, "/api/preview", al.Inputs{
		"formula": src, "inputs": stock, "execute": true, "plain_text_export": true,
	}, okOrigin, 200)
	before := base64.StdEncoding.EncodeToString(ownedPNGPairFixture(t, false))
	after := base64.StdEncoding.EncodeToString(ownedPNGPairFixture(t, true))
	pair, _ := json.Marshal(al.Inputs{"before": before, "after": after})
	preview := pngPairPost(t, &wb, ctx, "/api/preview", al.Inputs{
		"formula": src, "inputs": string(pair), "execute": true, pngPairSamplePin: inspection["hash"],
	}, okOrigin, 200)
	if len(preview) != 4 || preview["hash"] != ordinary["hash"] || preview["canonical"] != ordinary["canonical"] ||
		!reflect.DeepEqual(preview["graph"], ordinary["graph"]) {
		t.Fatal("private envelope is not the existing ordinary graph/output profile")
	}
	wire, _ := json.Marshal(preview)
	if bytes.Contains(wire, []byte(before)) || bytes.Contains(wire, []byte(after)) {
		t.Fatal("response echoed a private PNG value")
	}
	value, err := al.Decode([]byte(preview["outputs"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	output := value.(al.Inputs)
	expected := al.Inputs{"width": int64(4), "height": int64(3), "changed": int64(2), "total": int64(12),
		"box": al.Inputs{"x": int64(1), "y": int64(0), "width": int64(3), "height": int64(3)}}
	if len(output) != 2 || !reflect.DeepEqual(output["diff"], expected) {
		t.Fatalf("wrong diff: %#v", output["diff"])
	}
	maskBytes, err := base64.StdEncoding.Strict().DecodeString(output["mask_base64"].(string))
	if err != nil {
		t.Fatal(err)
	}
	mask, err := png.Decode(bytes.NewReader(maskBytes))
	if err != nil {
		t.Fatal(err)
	}
	gray, ok := mask.(*image.Gray)
	if !ok || gray.Bounds() != image.Rect(0, 0, 4, 3) {
		t.Fatal("mask not exact Grayscale 8-bit 4 × 3")
	}
	for y := range 3 {
		for x := range 4 {
			want := byte(0)
			if (x == 1 && y == 0) || (x == 3 && y == 2) {
				want = 255
			}
			if gray.GrayAt(x, y).Y != want {
				t.Fatalf("wrong mask sample at (%d,%d)", x, y)
			}
		}
	}
}

func TestStudioPNGPairSampleExactTransportAndSingleDispatch(t *testing.T) {
	var registry al.Registry
	diffCalls, maskCalls := 0, 0
	ports := al.Ports{"before": al.String, "after": al.String}
	for _, op := range []struct {
		name string
		kind al.Kind
		run  func(context.Context, al.Inputs) (any, error)
	}{
		{"image.diff_png_rgba8", al.Object, func(context.Context, al.Inputs) (any, error) { diffCalls++; return al.Inputs{}, nil }},
		{"image.diff_mask_png_rgba8", al.String, func(context.Context, al.Inputs) (any, error) { maskCalls++; return "owned-sentinel", nil }},
	} {
		if e := registry.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Effect: al.Pure, Inputs: ports, Output: op.kind}, Apply: op.run}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	src, _ := pngpixelregression.Fixture()
	plan, _, err := wb.compilePreviewDocument(src)
	if err != nil {
		t.Fatal(err)
	}
	pair := `{"before":"c2VjcmV0LWJlZm9yZQ==","after":"c2VjcmV0LWFmdGVy"}`
	request := func(extra al.Inputs) al.Inputs {
		req := al.Inputs{"formula": src, "inputs": pair, "execute": true, pngPairSamplePin: plan.Hash()}
		for k, v := range extra {
			req[k] = v
		}
		return req
	}
	base := context.Background()
	canceled, cancel := context.WithCancel(base)
	cancel()
	for _, tc := range []struct {
		name, path string
		status     int
		code       al.Code
		origin     []string
		extra      al.Inputs
		canceled   bool
	}{
		{"forced empty query", "/api/preview?", 400, al.Invalid, nil, nil, false},
		{"stream route", "/api/preview-stream", 400, al.Invalid, nil, nil, false},
		{"wrong origin", "/api/preview", 403, al.Denied, []string{"http://127.0.0.1:7072"}, nil, false},
		{"duplicate origins", "/api/preview", 403, al.Denied, []string{"http://127.0.0.1:7071", "http://127.0.0.1:7071"}, nil, false},
		{"literal null origin", "/api/preview", 403, al.Denied, []string{"null"}, nil, false},
		{"mixed EPUB", "/api/preview", 400, al.Invalid, nil, al.Inputs{"epub_sample_plan": plan.Hash()}, false},
		{"mixed chart", "/api/preview", 400, al.Invalid, nil, al.Inputs{"chart_layout": true}, false},
		{"mixed step", "/api/preview", 400, al.Invalid, nil, al.Inputs{"step_detail": true}, false},
		{"mixed trace", "/api/preview", 400, al.Invalid, nil, al.Inputs{"trace": "top_level"}, false},
		{"nonexecution", "/api/preview", 400, al.Invalid, nil, al.Inputs{"execute": false}, false},
		{"wrong pin type", "/api/preview", 400, al.Invalid, nil, al.Inputs{pngPairSamplePin: false}, false},
		{"stale pin", "/api/preview", 422, al.Conflict, nil, al.Inputs{pngPairSamplePin: strings.Repeat("0", 64)}, false},
		{"wrong source bytes", "/api/preview", 422, al.Conflict, nil, al.Inputs{"formula": src + "\n"}, false},
		{"invalid source bytes", "/api/preview", 422, al.Conflict, nil, al.Inputs{"formula": "not source at all"}, false},
		{"duplicate ports", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"YQ==","before":"Yg==","after":"Yw=="}`}, false},
		{"forged port", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"YQ==","filename":"Yg=="}`}, false},
		{"missing port", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"YQ=="}`}, false},
		{"noncanonical whitespace", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"YQ==\n","after":"Yg=="}`}, false},
		{"noncanonical pad", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"YR==","after":"Yg=="}`}, false},
		{"empty file", "/api/preview", 422, al.Invalid, nil, al.Inputs{"inputs": `{"before":"","after":"Yg=="}`}, false},
		{"canceled", "/api/preview", 422, al.Canceled, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := base
			if tc.canceled {
				ctx = canceled
			}
			got := pngPairPost(t, &wb, ctx, tc.path, request(tc.extra), tc.origin, tc.status)
			e, ok := got["error"].(al.Inputs)
			if len(got) != 1 || !ok || e["code"] != string(tc.code) || diffCalls != 0 || maskCalls != 0 {
				t.Fatalf("request reached handler or refused wrongly: %#v (calls %d/%d)", got, diffCalls, maskCalls)
			}
			wire, _ := json.Marshal(got)
			if bytes.Contains(wire, []byte("c2VjcmV0")) || got["location"] != nil {
				t.Fatalf("private evidence in error")
			}
		})
	}
	encoded := base64.StdEncoding.EncodeToString(make([]byte, pngPairSampleFileBytes))
	exact, _ := json.Marshal(al.Inputs{"before": encoded, "after": encoded})
	if len(exact) != 491544 || len(exact) > maxInputs {
		t.Fatalf("incorrect pair headroom: %d", len(exact))
	}
	over := base64.StdEncoding.EncodeToString(make([]byte, pngPairSampleFileBytes+1))
	for _, tooBig := range []al.Inputs{{"before": over, "after": encoded}, {"before": encoded, "after": over}} {
		raw, _ := json.Marshal(tooBig)
		got := pngPairPost(t, &wb, base, "/api/preview", request(al.Inputs{"inputs": string(raw)}), nil, 413)
		if got["error"].(al.Inputs)["code"] != "limit" || diffCalls != 0 || maskCalls != 0 {
			t.Fatal("one-byte oversized file was not refused before dispatch")
		}
	}
	pngPairPost(t, &wb, base, "/api/preview", request(al.Inputs{"inputs": string(exact)}), nil, 200)
	if diffCalls != 1 || maskCalls != 1 {
		t.Fatalf("one request dispatched %d/%d handlers", diffCalls, maskCalls)
	}
}
