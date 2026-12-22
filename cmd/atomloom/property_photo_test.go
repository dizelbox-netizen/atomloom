package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func propertyPhotoPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	img.SetNRGBA(1, 1, color.NRGBA{R: 180, G: 130, B: 92, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func propertyPhotoBundleJSON(t *testing.T, rows ...al.Inputs) []byte {
	t.Helper()
	raw, err := json.Marshal(al.Inputs{"schema": 1, "photos": rows})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPropertyPhotoBundlePinAndValidation(t *testing.T) {
	rawPNG := propertyPhotoPNG(t, 7, 5)
	b64 := base64.StdEncoding.EncodeToString(rawPNG)
	row := func(id, photo string) al.Inputs { return al.Inputs{"external_id": id, "png_base64": photo} }
	bundle := propertyPhotoBundleJSON(t, row("a", b64))
	pin := appShadowSHA(bundle)
	photos, err := decodePropertyPhotoBundle(bundle, pin)
	if err != nil || len(photos) != 1 {
		t.Fatal(err)
	}
	canonical, err := base64.StdEncoding.DecodeString(photos["a"].base64)
	if err != nil || photos["a"].pin != appShadowSHA(canonical) {
		t.Fatal("canonical bytes not bound to their own pin", err)
	}
	img, err := png.Decode(bytes.NewReader(canonical))
	if err != nil || img.Bounds().Dx() != 7 || img.Bounds().Dy() != 5 {
		t.Fatal("pixels failed round trip", err)
	}
	wide := base64.StdEncoding.EncodeToString(propertyPhotoPNG(t, 65, 5))
	for _, tc := range []struct {
		label string
		data  []byte
		pin   string
		want  al.Code
	}{
		{"wrong-pin", bundle, strings.Repeat("0", 64), al.Conflict},
		{"duplicate-id", propertyPhotoBundleJSON(t, row("a", b64), row("a", b64)), "", al.Conflict},
		{"wide", propertyPhotoBundleJSON(t, row("a", wide)), "", al.Limit},
		{"oversize", propertyPhotoBundleJSON(t, row("a", strings.Repeat("A", 12000))), "", al.Limit},
		{"wrong-format", propertyPhotoBundleJSON(t, row("a", "R0lGODlh")), "", al.Invalid},
		{"linebreak", propertyPhotoBundleJSON(t, row("a", b64+"\n")), "", al.Invalid},
		{"url", propertyPhotoBundleJSON(t, row("a", "https://example.invalid/x")), "", al.Invalid},
		{"filename", propertyPhotoBundleJSON(t, al.Inputs{"external_id": "a", "filename": "/a.png"}), "", al.Invalid},
	} {
		t.Run(tc.label, func(t *testing.T) {
			pin := tc.pin
			if pin == "" {
				pin = appShadowSHA(tc.data)
			}
			got, err := decodePropertyPhotoBundle(tc.data, pin)
			if got != nil || !al.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPropertyPhotoFixedTemplateMatchesIDAndDigest(t *testing.T) {
	png := propertyPhotoPNG(t, 7, 5)
	photo, err := canonicalPropertyPhoto(base64.StdEncoding.EncodeToString(png))
	if err != nil {
		t.Fatal(err)
	}
	row := func(id, title, ref string) al.Inputs {
		return al.Inputs{
			"external_id": id, "title": title, "photo_ref": ref, "status": "active",
			"price": al.Inputs{"currency": "RUB", "minor": int64(9007199254740993)},
		}
	}
	record := propertyRegistryRecord{State: al.Inputs{
		"scope": "Киров <script>",
		"listings": []any{
			row("a", "Фото <img src=x>", "sha256:"+photo.pin),
			row("b", "Wrong digest", "sha256:"+strings.Repeat("0", 64)),
			row("c", "Wrong ID", "sha256:"+photo.pin),
			row("d", "Remote reference", "https://example.invalid/photo.png"),
		},
	}}
	body, err := renderPropertyPhotoPage(record, map[string]propertyPhotoAsset{"a": photo, "b": photo, "d": photo})
	if err != nil {
		t.Fatal(err)
	}
	view := string(body)
	if strings.Count(view, "<img ") != 1 || strings.Count(view, "Локальное фото отсутствует") != 3 ||
		!strings.Contains(view, "src=\"data:image/png;base64,") || !strings.Contains(view, "9007199254740993 RUB") ||
		!strings.Contains(view, "Фото &lt;img src=x&gt;") || !strings.Contains(view, "Киров &lt;script&gt;") ||
		strings.Contains(view, "example.invalid") || strings.Contains(view, "<script") || strings.Contains(view, "<a ") {
		t.Fatal(view)
	}
}

func TestPropertyPhotoRouteAndNumericLoopbackGuard(t *testing.T) {
	handler := propertyPhotoHandler(t.TempDir(), nil)
	for _, tc := range []struct {
		method, path, site string
		status             int
	}{
		{"GET", "/photo.png", "", 404},
		{"GET", "/?asset=private", "", 404},
		{"POST", "/", "", 405},
		{"GET", "/", "cross-site", 403},
		{"GET", "/", "", 503}, // No registry: never render a fallback demo.
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != tc.status || resp.Header().Get("Content-Security-Policy") != propertyServeCSP ||
			strings.Contains(resp.Body.String(), "data:image") {
			t.Fatal(tc, resp.Code, resp.Header(), resp.Body.String())
		}
	}
	args := []string{"property-photo-preview", "--store", "store", "--bundle", "bundle.json", strings.Repeat("0", 64), "--addr", "0.0.0.0:0"}
	if _, err := parsePropertyPhotoOptions(args); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
	args[7] = "127.0.0.1:0"
	if _, err := parsePropertyPhotoOptions(args); err != nil {
		t.Fatal(err)
	}
}
