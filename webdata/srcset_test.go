package webdata

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSrcsetParseSavedCandidates(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want []any
	}{
		{" \t\r\n\f", []any{}},
		{"/one.png, ../два.png 02.500x,//cdn.example/three.png?q=%2c 0.125000x", []any{
			al.Inputs{"url": "/one.png", "width": nil, "density": "1"},
			al.Inputs{"url": "../два.png", "width": nil, "density": "02.500"},
			al.Inputs{"url": "//cdn.example/three.png?q=%2c", "width": nil, "density": "0.125000"},
		}},
		{"a.png ,b.png 2x", []any{
			al.Inputs{"url": "a.png", "width": nil, "density": "1"},
			al.Inputs{"url": "b.png", "width": nil, "density": "2"},
		}},
		{"fine.png 0.000001x, twice.png 0.000002x", []any{
			al.Inputs{"url": "fine.png", "width": nil, "density": "0.000001"},
			al.Inputs{"url": "twice.png", "width": nil, "density": "0.000002"},
		}},
		{"b.png 9223372036854775807w,a.png 000360w", []any{
			al.Inputs{"url": "b.png", "width": int64(math.MaxInt64), "density": nil},
			al.Inputs{"url": "a.png", "width": int64(360), "density": nil},
		}},
		{"same.png 2x, same.png 999999.999999x", []any{
			al.Inputs{"url": "same.png", "width": nil, "density": "2"},
			al.Inputs{"url": "same.png", "width": nil, "density": "999999.999999"},
		}},
	} {
		got, err := parseSrcset(t.Context(), al.Inputs{"srcset": tt.raw})
		if err != nil || !reflect.DeepEqual(tt.want, got) {
			t.Fatalf("parse %q: %#v %v", tt.raw, got, err)
		}
	}
}

func TestSrcsetRefusesMalformedAndAmbiguous(t *testing.T) {
	for _, raw := range []string{
		"a.png 1x, b.png 1.0x", "a.png 000.100000x, b.png 0.1x", "a.png, b.png 01.000x", "a.png, b.png",
		"a.png 02w, b.png 2w", "a.png 2w, b.png 1x", "a.png 2w, b.png",
		", a.png", "a.png,", "a.png 1x,", "a.png 1x,, b.png 2x",
		"a.png,b.png 1x", "/a,b.png 2x", "data:image/png;base64,AAAA 2x", "DATA:, x.png 2x",
		"a.png 0w", "a.png 9223372036854775808w", "a.png 1000000x", "a.png 1.0000001x",
		"a.png 0.000x", "a.png +1x", "a.png .5x", "a.png 1.x", "a.png 1e0x", "a.png 2X",
		"a.png 1x 2x", "a.png 2w 3h", "a.png (1x)", "a.png\v1x", "a.png\u00a01x", "a.png\xff",
	} {
		got, err := parseSrcset(t.Context(), al.Inputs{"srcset": raw})
		if got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("expected refusal with no rows for %q; got %#v %v", raw, got, err)
		}
	}
}

func TestSrcsetExactBoundsAndCancellation(t *testing.T) {
	parts := make([]string, srcsetCandidates)
	for i := range parts {
		parts[i] = fmt.Sprintf("image.png %dw", i+1)
	}
	limitRows := strings.Join(parts, ",")
	limitURL := strings.Repeat("a", srcsetURLBytes)
	limitUTF8 := strings.Repeat("é", srcsetURLBytes/2)
	limitInput := "a" + strings.Repeat(" ", srcsetBytes-1)
	for _, tt := range []struct {
		raw  string
		rows int
	}{{limitRows, 64}, {limitURL, 1}, {limitUTF8, 1}, {limitInput, 1}} {
		got, err := parseSrcset(t.Context(), al.Inputs{"srcset": tt.raw})
		if err != nil || len(got.([]any)) != tt.rows {
			t.Fatal("exact cap rejected", err)
		}
	}
	for _, raw := range []string{limitRows + ",image.png 65w", limitURL + "a", limitUTF8 + "é", limitInput + " "} {
		got, err := parseSrcset(t.Context(), al.Inputs{"srcset": raw})
		if got != nil || !al.Is(err, al.Limit) {
			t.Fatal("over-cap accepted", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := parseSrcset(ctx, al.Inputs{"srcset": ""})
	if got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("cancellation accepted", err)
	}
}
