package webdata

import (
	"context"
	"encoding/xml"
	"regexp"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	gpxNS            = "http://www.topografix.com/GPX/1/1"
	gpxMaxBytes      = 256 << 10
	gpxMaxTracks     = 64
	gpxMaxSegments   = 512
	gpxMaxPoints     = 4096
	gpxMaxLabelBytes = 1024
)

var (
	gpxUTC       = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|\+00:00)$`)
	gpxElevation = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)
)

func registerGPX(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "gpx.decode_trackpoints_e6", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			rows, err := decodeGPXTrackpoints(ctx, in["text"].(string))
			if err != nil {
				return nil, err
			}
			return rows, nil
		},
	})
}

func gpxNamed(n *xn, local string) bool { return n.name == (xml.Name{Space: gpxNS, Local: local}) }

func gpxSpace(n *xn) bool { return strings.Trim(n.text.String(), " \t\r\n") == "" }

func gpxElement(n *xn, local string) bool { return gpxNamed(n, local) && len(n.a) == 0 && gpxSpace(n) }

func gpxLeaf(n *xn) bool { return n.name.Space == gpxNS && len(n.a) == 0 && len(n.kids) == 0 }

func gpxDigit(c byte) bool { return c >= '0' && c <= '9' }

func gpxE6(s string) (int64, bool) {
	if len(s) == 0 || len(s) > 11 {
		return 0, false
	}
	sign := int64(1)
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	whole, frac, dot := strings.Cut(s, ".")
	if len(whole) < 1 || len(whole) > 3 || dot && (len(frac) < 1 || len(frac) > 6) {
		return 0, false
	}
	var n, f int64
	for i := 0; i < len(whole); i++ {
		if !gpxDigit(whole[i]) {
			return 0, false
		}
		n = n*10 + int64(whole[i]-'0')
	}
	for i := 0; i < 6; i++ {
		f *= 10
		if i >= len(frac) {
			continue
		}
		if !gpxDigit(frac[i]) {
			return 0, false
		}
		f += int64(frac[i] - '0')
	}
	return sign * (n*1_000_000 + f), true
}

func gpxTime(raw string) (string, bool) {
	if !gpxUTC.MatchString(raw) {
		return "", false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || t.Year() == 0 {
		return "", false
	}
	return t.UTC().Format(time.RFC3339Nano), true
}

// Optional scalars are a closed subsequence of the respective GPX 1.1 XSD type.
func gpxScalar(n *xn, order []string, previous int) (int, error) {
	if !gpxLeaf(n) {
		return 0, al.Reject(al.Invalid)
	}
	value := n.text.String()
	if len(value) > gpxMaxLabelBytes {
		return 0, al.Reject(al.Limit)
	}
	for i, name := range order {
		if name != n.name.Local || i <= previous {
			continue
		}
		switch name {
		case "number":
			if len(value) == 0 || len(value) > 16 {
				return 0, al.Reject(al.Invalid)
			}
			for j := range value {
				if !gpxDigit(value[j]) {
					return 0, al.Reject(al.Invalid)
				}
			}
		case "time":
			if _, ok := gpxTime(value); !ok {
				return 0, al.Reject(al.Invalid)
			}
		case "ele":
			if len(value) > 32 || !gpxElevation.MatchString(value) {
				return 0, al.Reject(al.Invalid)
			}
		}
		return i, nil
	}
	return 0, al.Reject(al.Invalid)
}

func gpxPoint(n *xn, track, segment, index int64) (al.Inputs, error) {
	if !gpxNamed(n, "trkpt") || len(n.a) != 2 || !gpxSpace(n) {
		return nil, al.Reject(al.Invalid)
	}
	var lat, lon string
	for _, a := range n.a {
		switch a.Name {
		case xml.Name{Local: "lat"}:
			lat = a.Value
		case xml.Name{Local: "lon"}:
			lon = a.Value
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	y, yOK := gpxE6(lat)
	x, xOK := gpxE6(lon)
	if !yOK || !xOK || y < -90_000_000 || y > 90_000_000 || x < -180_000_000 || x >= 180_000_000 {
		return nil, al.Reject(al.Invalid)
	}
	var at any
	prev := -1
	for _, k := range n.kids {
		i, err := gpxScalar(k, []string{"ele", "time"}, prev)
		if err != nil {
			return nil, err
		}
		prev = i
		if i == 1 {
			at, _ = gpxTime(k.text.String())
		}
	}
	return al.Inputs{"track": track, "segment": segment, "index": index, "lat_e6": y, "lon_e6": x, "at": at}, nil
}

func decodeGPXTrackpoints(ctx context.Context, source string) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(source) > gpxMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	root, err := parseXML10UTF8(source)
	if err != nil {
		return nil, err
	}
	if !gpxNamed(root, "gpx") || len(root.a) != 2 || !gpxSpace(root) {
		return nil, al.Reject(al.Invalid)
	}
	var version, creator string
	for _, a := range root.a {
		switch a.Name {
		case xml.Name{Local: "version"}:
			version = a.Value
		case xml.Name{Local: "creator"}:
			creator = a.Value
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if len(creator) > gpxMaxLabelBytes {
		return nil, al.Reject(al.Limit)
	}
	if version != "1.1" || strings.TrimSpace(creator) == "" {
		return nil, al.Reject(al.Invalid)
	}
	var track, totalSegments int64
	rows := []any{}
	for pos, t := range root.kids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if pos == 0 && gpxElement(t, "metadata") {
			prev := -1
			for _, k := range t.kids {
				prev, err = gpxScalar(k, []string{"name", "desc", "time", "keywords"}, prev)
				if err != nil {
					return nil, err
				}
			}
			continue
		}
		if !gpxElement(t, "trk") {
			return nil, al.Reject(al.Invalid)
		}
		track++
		if track > gpxMaxTracks {
			return nil, al.Reject(al.Limit)
		}
		var segment int64
		prev := -1
		for _, s := range t.kids {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if segment == 0 && !gpxNamed(s, "trkseg") {
				prev, err = gpxScalar(s, []string{"name", "cmt", "desc", "src", "number", "type"}, prev)
				if err != nil {
					return nil, err
				}
				continue
			}
			if !gpxElement(s, "trkseg") {
				return nil, al.Reject(al.Invalid)
			}
			totalSegments++
			segment++
			if totalSegments > gpxMaxSegments {
				return nil, al.Reject(al.Limit)
			}
			for idx, p := range s.kids {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if len(rows) >= gpxMaxPoints {
					return nil, al.Reject(al.Limit)
				}
				row, e := gpxPoint(p, track, segment, int64(idx+1))
				if e != nil {
					return nil, e
				}
				rows = append(rows, row)
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return rows, nil
}
