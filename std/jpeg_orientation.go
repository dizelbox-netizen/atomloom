package std

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

const jpegOrientationMarkerLimit = 256
const jpegOrientationIFDLimit = 512

func registerJPEGOrientation(r *al.Registry) error {
	if err := add(r, "image.jpeg_orientation", al.Ports{"data": al.String}, al.Object, jpegOrientation); err != nil {
		return err
	}
	if err := registerJPEGThumbnail(r); err != nil {
		return err
	}
	return registerJPEGOrientedPNG(r)
}

func jpegOrientation(in al.Inputs) (any, error) {
	geometry, err := rasterHeader(in)
	if err != nil {
		return nil, err
	}
	header := geometry.(al.Inputs)
	if header["format"] != "jpeg" {
		return bad()
	}
	// rasterHeader already checked canonical Base64 and common raster limits.
	raw, err := base64.StdEncoding.Strict().DecodeString(in["data"].(string))
	if err != nil {
		return bad()
	}
	orientation, err := jpegHeaderOrientation(raw)
	if err != nil {
		return nil, err
	}
	w, h := header["width"].(int64), header["height"].(int64)
	dw, dh := w, h
	var reported any
	if orientation != 0 {
		reported = orientation
		if orientation >= 5 {
			dw, dh = h, w
		}
	}
	return al.Inputs{"orientation": reported, "stored_width": w, "stored_height": h, "display_width": dw, "display_height": dh}, nil
}

// Scan framed pre-SOS marker segments only. No entropy-coded data, later
// scans, decoder output, or opaque APP payloads other than the Exif prefix.
func jpegHeaderOrientation(raw []byte) (int64, error) {
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xd8 {
		return 0, al.Reject(al.Invalid)
	}
	at := 2
	seenExif := false
	var orientation int64
	for n := 0; at < len(raw); n++ {
		if n >= jpegOrientationMarkerLimit {
			return 0, al.Reject(al.Limit)
		}
		if raw[at] != 0xff {
			return 0, al.Reject(al.Invalid)
		}
		for at < len(raw) && raw[at] == 0xff {
			at++
		}
		if at == len(raw) {
			return 0, al.Reject(al.Invalid)
		}
		marker := raw[at]
		at++
		if marker == 0x01 {
			continue
		} // TEM has no length.
		if marker == 0 || marker >= 0xd0 && marker <= 0xd9 || len(raw)-at < 2 {
			return 0, al.Reject(al.Invalid)
		}
		size := int(binary.BigEndian.Uint16(raw[at:]))
		if size < 2 || size > len(raw)-at {
			return 0, al.Reject(al.Invalid)
		}
		payload := raw[at+2 : at+size]
		at += size
		if marker == 0xda {
			// Minimal structural SOS (count plus 2 bytes/component and
			// three spectral bytes); pixel/scan validity is not asserted.
			if len(payload) < 6 || int(payload[0]) < 1 || len(payload) != 4+2*int(payload[0]) {
				return 0, al.Reject(al.Invalid)
			}
			return orientation, nil
		}
		if marker != 0xe1 || !bytes.HasPrefix(payload, []byte("Exif")) {
			continue
		}
		if seenExif || !bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
			return 0, al.Reject(al.Invalid)
		}
		seenExif = true
		var err error
		orientation, err = jpegIFD0Orientation(payload[6:])
		if err != nil {
			return 0, err
		}
	}
	return 0, al.Reject(al.Invalid)
}

func jpegIFD0Orientation(tiff []byte) (int64, error) {
	invalid := func() (int64, error) { return 0, al.Reject(al.Invalid) }
	if len(tiff) < 8 {
		return invalid()
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return invalid()
	}
	if order.Uint16(tiff[2:]) != 42 {
		return invalid()
	}
	offset := order.Uint32(tiff[4:])
	if offset < 8 || offset%2 != 0 || uint64(offset)+2 > uint64(len(tiff)) {
		return invalid()
	}
	table := tiff[int(offset):]
	count := int(order.Uint16(table))
	if count > jpegOrientationIFDLimit {
		return 0, al.Reject(al.Limit)
	}
	if len(table) < 2+12*count+4 {
		return invalid()
	}
	var found int64
	for n := 0; n < count; n++ {
		entry := table[2+12*n : 2+12*(n+1)]
		if order.Uint16(entry) != 0x0112 {
			continue
		}
		if found != 0 || order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 {
			return invalid()
		}
		value := order.Uint16(entry[8:])
		if value < 1 || value > 8 {
			return invalid()
		}
		found = int64(value)
	}
	// Neither next IFDs nor any opaque tag pointers are dereferenced.
	return found, nil
}
