package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func gpxTestDoc(body string) string {
	return `<gpx xmlns="http://www.topografix.com/GPX/1/1" version="1.1" creator="Owned test">` + body + `</gpx>`
}

func gpxCompiler(t *testing.T) al.Compiler {
	t.Helper()
	var r al.Registry
	if err := Register(&r); err != nil {
		t.Fatal(err)
	}
	return al.Compiler{Atoms: r.Snapshot()}
}

func TestGPXNativeOrdinalsExactAndUTC(t *testing.T) {
	compiler := gpxCompiler(t)
	row := func(track, segment, idx, y, x int64, at any) any {
		return al.Inputs{"track": track, "segment": segment, "index": idx, "lat_e6": y, "lon_e6": x, "at": at}
	}
	text := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" + gpxTestDoc(`
	  <metadata><name>Синтетический трек</name><time>2000-01-02T03:04:05Z</time></metadata>
	  <trk><name>Первая</name><trkseg/>
	    <trkseg><trkpt lon="-180.000000" lat="90"><ele>-12.5</ele><time>2026-03-04T05:06:08.123456789+00:00</time></trkpt>
	    <trkpt lat="-90" lon="179.999999"><time>2026-03-04T05:06:07.0100Z</time></trkpt>
	    <trkpt lat="+001.000001" lon="-0.000000"/></trkseg>
	    <trkseg><trkpt lat="1.000001" lon="0"/></trkseg>
	  </trk><trk/><trk><number>2</number><trkseg><trkpt lat="-0.000001" lon="-0.000001"/></trkseg></trk>`)
	want := []any{row(1, 2, 1, 90_000_000, -180_000_000, "2026-03-04T05:06:08.123456789Z"), row(1, 2, 2, -90_000_000, 179_999_999, "2026-03-04T05:06:07.01Z"), row(1, 2, 3, 1_000_001, 0, nil), row(1, 3, 1, 1_000_001, 0, nil), row(3, 1, 1, -1, -1, nil)}
	got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": text}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v, want %#v", got, err, want)
	}
	prefixed := `<g:gpx xmlns:g="http://www.topografix.com/GPX/1/1" creator="x" version="1.1"><g:trk><g:trkseg><g:trkpt lon="1" lat="2"/></g:trkseg></g:trk></g:gpx>`
	got, err = compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": prefixed}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, []any{row(1, 1, 1, 2_000_000, 1_000_000, nil)}) {
		t.Fatalf("prefix got %#v err %v", got, err)
	}
	got, err = compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": gpxTestDoc("<trk><trkseg/></trk>")}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty route got %#v err %v", got, err)
	}
}

func TestGPXNativeRejectsMalformedAndBounds(t *testing.T) {
	compiler := gpxCompiler(t)
	point := func(attrs, children string) string {
		return "<trk><trkseg><trkpt " + attrs + ">" + children + "</trkpt></trkseg></trk>"
	}
	valid := point(`lat="1" lon="2"`, "")
	for _, tc := range []struct{ name, text string }{
		{"wrong-namespace", strings.ReplaceAll(gpxTestDoc(valid), gpxNS, "urn:not-gpx")},
		{"wrong-version", strings.Replace(gpxTestDoc(valid), `version="1.1"`, `version="1.0"`, 1)},
		{"no-creator", strings.Replace(gpxTestDoc(valid), ` creator="Owned test"`, "", 1)},
		{"spoofed-point", gpxTestDoc(strings.Replace(valid, "<trkpt ", "<trkpt xmlns=\"urn:not-gpx\" ", 1))},
		{"route", gpxTestDoc("<rte/>")}, {"waypoint", gpxTestDoc(`<wpt lat="1" lon="2"/>`)},
		{"duplicate-attr", gpxTestDoc(point(`lat="1" lon="2" lat="3"`, ""))},
		{"missing-attr", gpxTestDoc(point(`lat="1"`, ""))},
		{"foreign-attr", gpxTestDoc(point(`lat="1" lon="2" xml:base="https://example.invalid/"`, ""))},
		{"positive-180", gpxTestDoc(point(`lat="0" lon="180"`, ""))},
		{"negative-out-of-range", gpxTestDoc(point(`lat="0" lon="-180.000001"`, ""))},
		{"latitude-out-of-range", gpxTestDoc(point(`lat="90.000001" lon="0"`, ""))},
		{"more-than-six-decimals", gpxTestDoc(point(`lat="1.0000000" lon="0"`, ""))},
		{"exponent", gpxTestDoc(point(`lat="1e1" lon="0"`, ""))},
		{"whitespace-coordinate", gpxTestDoc(point(`lat=" 1" lon="0"`, ""))},
		{"duplicate-time", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00Z</time><time>2026-01-01T00:00:00Z</time>"))},
		{"not-utc", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00+01:00</time>"))},
		{"unknown-offset", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00-00:00</time>"))},
		{"no-timezone", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00</time>"))},
		{"impossible-day", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-02-30T00:00:00Z</time>"))},
		{"leap-second", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2016-12-31T23:59:60Z</time>"))},
		{"excess-time-precision", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00.1234567890Z</time>"))},
		{"unsupported-extension", gpxTestDoc(point(`lat="1" lon="2"`, `<extensions xmlns:f="urn:f"><f:time/></extensions>`))},
		{"time-before-ele", gpxTestDoc(point(`lat="1" lon="2"`, "<time>2026-01-01T00:00:00Z</time><ele>1</ele>"))},
		{"second-root", gpxTestDoc(valid) + "<x/>"},
		{"dtd", "<!DOCTYPE gpx>" + gpxTestDoc(valid)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": tc.text}, al.Limits{})
			if got != nil || !al.Is(err, al.Invalid) {
				t.Fatalf("got %#v err %v", got, err)
			}
		})
	}
	for _, tc := range []struct{ name, source string }{
		{"bytes", gpxTestDoc(valid) + strings.Repeat(" ", gpxMaxBytes)},
		{"tracks", gpxTestDoc(strings.Repeat("<trk/>", gpxMaxTracks+1))},
		{"segments", gpxTestDoc("<trk>" + strings.Repeat("<trkseg/>", gpxMaxSegments+1) + "</trk>")},
		{"points", gpxTestDoc("<trk><trkseg>" + strings.Repeat(`<trkpt lat="0" lon="0"/>`, gpxMaxPoints+1) + "</trkseg></trk>")},
		{"label-length", gpxTestDoc("<trk><name>" + strings.Repeat("x", gpxMaxLabelBytes+1) + "</name></trk>")},
		{"xml-depth", gpxTestDoc(strings.Repeat("<trk>", 33) + strings.Repeat("</trk>", 33))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": tc.source}, al.Limits{})
			if got != nil || !al.Is(err, al.Limit) {
				t.Fatalf("got %#v err %v", got, err)
			}
		})
	}
	t.Run("exact-caps", func(t *testing.T) {
		text := gpxTestDoc(strings.Repeat("<trk/>", gpxMaxTracks-1) + "<trk>" + strings.Repeat("<trkseg/>", gpxMaxSegments-1) + "<trkseg>" + strings.Repeat(`<trkpt lat="0" lon="0"/>`, gpxMaxPoints) + "</trkseg></trk>")
		got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": text}, al.Limits{})
		if err != nil || len(got.([]any)) != gpxMaxPoints {
			t.Fatalf("exact limits failed: %v", err)
		}
		last := got.([]any)[gpxMaxPoints-1].(al.Inputs)
		if last["track"] != int64(gpxMaxTracks) || last["segment"] != int64(gpxMaxSegments) || last["index"] != int64(gpxMaxPoints) {
			t.Fatal(last)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := decodeGPXTrackpoints(ctx, gpxTestDoc(valid)); out != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("missed cancellation: %#v %v", out, err)
	}
}

func TestGPXNativeValidatesInitialXMLDeclaration(t *testing.T) {
	compiler := gpxCompiler(t)
	body := gpxTestDoc(`<trk><trkseg><trkpt lat="1" lon="2"/></trkseg></trk>`)
	for _, declaration := range []string{
		"", "\ufeff",
		"<?xml version='1.0'?>",
		"<?xml version = \"1.0\" standalone = 'no' ?>",
		"\ufeff<?xml\nversion = '1.0'\tencoding = \"uTf-8\"\r\nstandalone='yes' ?>\n",
	} {
		got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": declaration + body}, al.Limits{})
		if err != nil || len(got.([]any)) != 1 {
			t.Errorf("valid %q: %#v %v", declaration, got, err)
		}
	}
	for _, declaration := range []string{
		"<?xml nonsense?>", "<?xml?>", "<?xml version='1.0' version='1.0'?>",
		"<?xml encoding='UTF-8'?>", "<?xml encoding='UTF-8' version='1.0'?>",
		"<?xml version='1.1'?>", "<?xml version='1.0' encoding='UTF-16'?>",
		"<?xml version='1.0' encoding='UTF-8' encoding='UTF-8'?>",
		"<?xml version='1.0' standalone='maybe'?>", "<?xml version='1.0' extra='x'?>",
		"<?xml version='1.0'encoding='UTF-8'?>", "<?xml version=\"1.0'?>",
		"<?xml version='1.0' standalone='yes' encoding='UTF-8'?>",
		" <?xml version='1.0'?>", "<!-- before --><?xml version='1.0'?>",
		"<?xml-stylesheet href='https://example.invalid/gpx.xsl'?>",
		"<?xml version='1.0'?><!DOCTYPE gpx SYSTEM 'https://example.invalid/gpx.dtd'>",
	} {
		got, err := compiler.Invoke(t.Context(), "gpx.decode_trackpoints_e6@1.0.0", al.Inputs{"text": declaration + body}, al.Limits{})
		if got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("malformed %q: %#v %v", declaration, got, err)
		}
	}
}
