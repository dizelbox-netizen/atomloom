package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedXMLInterchange(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	op := al.Inputs{"version": "2.0", "head_title": "A & B", "outlines": []any{al.Inputs{"attributes": []any{al.Inputs{"name": "text", "value": "folder"}}, "children": []any{al.Inputs{"attributes": []any{al.Inputs{"name": "text", "value": "item"}, al.Inputs{"name": "xmlUrl", "value": "literal:a&b"}}, "children": []any{}}}}}}
	os := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<opml version=\"2.0\"><head><title>A &amp; B</title></head><body><outline text=\"folder\"><outline text=\"item\" xmlUrl=\"literal:a&amp;b\"/></outline></body></opml>\n"
	xp := al.Inputs{"title": "Fixture", "tracks": []any{al.Inputs{"locations": []any{"literal:one", "literal:two"}, "identifiers": []any{}, "title": "Ω", "duration_ms": int64(9223372036854775807)}}}
	xs := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<playlist version=\"1\" xmlns=\"http://xspf.org/ns/0/\"><title>Fixture</title><trackList><track><location>literal:one</location><location>literal:two</location><title>Ω</title><duration>9223372036854775807</duration></track></trackList></playlist>\n"
	km := al.Inputs{"name": nil, "points": []any{al.Inputs{"name": "P", "longitude": "-180", "latitude": "90", "altitude": "-0.25"}}}
	ks := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<kml xmlns=\"http://www.opengis.net/kml/2.2\"><Document><Placemark><name>P</name><Point><coordinates>-180,90,-0.25</coordinates></Point></Placemark></Document></kml>\n"
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"opml read", savedOPMLTreeRead, text(os), op, []al.Inputs{text("<!DOCTYPE opml><opml version=\"2.0\"><head/><body/></opml>"), text("<opml version=\"2.0\"><head/><body><outline/></body></opml>")}},
		{"opml write", savedOPMLTreeWrite, al.Inputs{"document": op}, os, []al.Inputs{al.Inputs{"document": al.Inputs{"version": "2.0", "head_title": nil, "outlines": []any{al.Inputs{"attributes": []any{}, "children": []any{}}}}}}},
		{"xspf read", savedXSPFRead, text(xs), xp, []al.Inputs{text("<playlist version=\"1\"><trackList/></playlist>"), text("<playlist xmlns=\"http://xspf.org/ns/0/\" version=\"1\"><trackList><track><duration>1</duration></track></trackList></playlist>")}},
		{"xspf write", savedXSPFWrite, al.Inputs{"document": xp}, xs, []al.Inputs{al.Inputs{"document": al.Inputs{"title": nil, "tracks": []any{al.Inputs{"locations": []any{}, "identifiers": []any{}}}}}}},
		{"kml read", savedKMLRead, text(ks), km, []al.Inputs{text("<kml xmlns=\"http://www.opengis.net/kml/2.2\"><Document><Placemark><Point><coordinates>181,1</coordinates></Point></Placemark></Document></kml>")}},
		{"kml write", savedKMLWrite, al.Inputs{"document": km}, ks, []al.Inputs{al.Inputs{"document": al.Inputs{"name": nil, "points": []any{al.Inputs{"longitude": "1", "latitude": "91"}}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", v, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatal("invalid accepted")
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
}
