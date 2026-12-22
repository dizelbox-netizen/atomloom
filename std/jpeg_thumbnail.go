package std

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jpegThumbnailMaxInput  = 256 << 10
	jpegThumbnailMaxSide   = 2048
	jpegThumbnailMaxPixels = 1 << 20
	jpegThumbnailMaxBox    = 240
	jpegThumbnailMaxPNG    = 128 << 10
)

func registerJPEGThumbnail(r *al.Registry) error {
	return add(r, "image.jpeg_thumbnail_png", al.Ports{"data": al.String,
		"box_width": al.Int, "box_height": al.Int}, al.Object, jpegThumbnailPNG)
}

// jpegThumbnailFrame checks the narrow frame envelope and all resource limits
// before the standard decoder allocates image pixels. This is not an entropy
// decoder; jpeg.Decode remains responsible for decoding the baseline scan.
func jpegThumbnailFrame(raw []byte) (int, int, error) {
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xd8 {
		return 0, 0, al.Reject(al.Invalid)
	}
	at, w, h, components := 2, 0, 0, 0
	for n := 0; at < len(raw); n++ {
		if n >= jpegOrientationMarkerLimit {
			return 0, 0, al.Reject(al.Limit)
		}
		if raw[at] != 0xff {
			break
		}
		for at < len(raw) && raw[at] == 0xff {
			at++
		}
		if len(raw)-at < 3 {
			break
		}
		marker := raw[at]
		at++
		size := int(binary.BigEndian.Uint16(raw[at:]))
		if size < 2 || size > len(raw)-at {
			break
		}
		payload := raw[at+2 : at+size]
		at += size
		switch {
		case marker == 0xc0: // Baseline sequential frame, not progressive.
			if components != 0 || len(payload) < 6 || payload[0] != 8 {
				return 0, 0, al.Reject(al.Invalid)
			}
			components = int(payload[5])
			if (components != 1 && components != 3) || len(payload) != 6+3*components {
				return 0, 0, al.Reject(al.Invalid)
			}
			h = int(binary.BigEndian.Uint16(payload[1:]))
			w = int(binary.BigEndian.Uint16(payload[3:]))
			if w < 1 || h < 1 {
				return 0, 0, al.Reject(al.Invalid)
			}
			if w > jpegThumbnailMaxSide || h > jpegThumbnailMaxSide || w > jpegThumbnailMaxPixels/h {
				return 0, 0, al.Reject(al.Limit)
			}
		case marker == 0xda: // Exactly one scan with all frame components.
			if components == 0 || len(payload) != 4+2*components || int(payload[0]) != components ||
				!bytes.Equal(payload[len(payload)-3:], []byte{0, 63, 0}) || !jpegThumbnailEOI(raw[at:]) {
				return 0, 0, al.Reject(al.Invalid)
			}
			return w, h, nil
		case marker == 0xc4 || marker == 0xdb || marker == 0xdd, // DHT, DQT, DRI
			marker >= 0xe0 && marker <= 0xef || marker == 0xfe: // APPn, COM
		default:
			return 0, 0, al.Reject(al.Invalid)
		}
	}
	return 0, 0, al.Reject(al.Invalid)
}

func jpegThumbnailEOI(scan []byte) bool {
	at := 0
	hasEntropy := false
	for at < len(scan) {
		end := bytes.IndexByte(scan[at:], 0xff)
		if end < 0 {
			return false
		}
		hasEntropy = hasEntropy || end > 0
		at += end + 1
		filled := false
		for at < len(scan) && scan[at] == 0xff {
			at++
			filled = true
		}
		if at == len(scan) {
			return false
		}
		marker := scan[at]
		at++
		switch {
		case marker == 0xd9:
			return at == len(scan) && hasEntropy
		case marker == 0 && !filled:
			hasEntropy = true
		case marker >= 0xd0 && marker <= 0xd7:
			// Stuffed FF byte or a framed restart marker, not an EOI.
		default:
			return false
		}
	}
	return false
}

// Map a display-oriented pixel back to its source coordinate. For codes 5–8
// the display width and height are swapped before these formulas are used.
func jpegThumbnailStoredXY(orientation int64, x, y, w, h int) (int, int) {
	switch orientation {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	default:
		return x, y
	}
}

type jpegThumbnailBuffer struct {
	bytes.Buffer
	max int
}

func (b *jpegThumbnailBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		return 0, al.Reject(al.Limit)
	}
	return b.Buffer.Write(p)
}

func jpegThumbnailPNG(in al.Inputs) (any, error) {
	boxW, boxH := in["box_width"].(int64), in["box_height"].(int64)
	if boxW < 1 || boxH < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if boxW > jpegThumbnailMaxBox || boxH > jpegThumbnailMaxBox {
		return nil, al.Reject(al.Limit)
	}
	raw, source, orientation, e := decodeBaselineJPEG(in["data"].(string))
	if e != nil {
		return nil, e
	}
	w, h := source.Bounds().Dx(), source.Bounds().Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	d, e := imageContainDimensions(al.Inputs{"width": int64(dw), "height": int64(dh),
		"box_width": boxW, "box_height": boxH, "upscale": false})
	if e != nil {
		return nil, e
	}
	dim := d.(al.Inputs)
	targetW, targetH := int(dim["width"].(int64)), int(dim["height"].(int64))
	picture := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
	for y := 0; y < targetH; y++ {
		for x := 0; x < targetW; x++ {
			displayX, displayY := (2*x+1)*dw/(2*targetW), (2*y+1)*dh/(2*targetH)
			sx, sy := jpegThumbnailStoredXY(orientation, displayX, displayY, w, h)
			p := color.NRGBAModel.Convert(source.At(sx, sy)).(color.NRGBA)
			p.A = 255
			picture.SetNRGBA(x, y, p)
		}
	}
	out := jpegThumbnailBuffer{max: jpegThumbnailMaxPNG}
	if e := png.Encode(&out, picture); e != nil {
		return nil, e
	}
	original, thumbnail := sha256.Sum256(raw), sha256.Sum256(out.Bytes())
	var exif any
	if orientation != 0 {
		exif = orientation
	}
	return al.Inputs{"png": base64.StdEncoding.EncodeToString(out.Bytes()), "source_sha256": hex.EncodeToString(original[:]),
		"png_sha256": hex.EncodeToString(thumbnail[:]), "stored_width": int64(w), "stored_height": int64(h),
		"width": int64(targetW), "height": int64(targetH), "exif_orientation": exif}, nil
}

// decodeBaselineJPEG admits the same finite full-raster profile for both
// thumbnail and display-oriented PNG encoding.
func decodeBaselineJPEG(data string) ([]byte, image.Image, int64, error) {
	if len(data) > base64.StdEncoding.EncodedLen(jpegThumbnailMaxInput) {
		return nil, nil, 0, al.Reject(al.Limit)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(data)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != data {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	if len(raw) > jpegThumbnailMaxInput {
		return nil, nil, 0, al.Reject(al.Limit)
	}
	w, h, e := jpegThumbnailFrame(raw)
	if e != nil {
		return nil, nil, 0, e
	}
	orientation, e := jpegHeaderOrientation(raw)
	if e != nil {
		return nil, nil, 0, e
	}
	source, e := jpeg.Decode(bytes.NewReader(raw))
	if e != nil || source.Bounds() != image.Rect(0, 0, w, h) {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	return raw, source, orientation, nil
}
