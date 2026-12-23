package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"hash/crc32"
	"reflect"
	"testing"
)

func metaInput(b []byte) al.Inputs { return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)} }
func TestSavedMetadataBatch(t *testing.T) {
	be, le := binary.BigEndian, binary.LittleEndian
	flac := make([]byte, 43)
	copy(flac, "fLaC")
	flac[4] = 128
	flac[7] = 34
	be.PutUint16(flac[8:10], 16)
	be.PutUint16(flac[10:12], 32)
	be.PutUint64(flac[18:26], 44100<<44|1<<41|15<<36|99)
	id3 := []byte("ID3\x03\x00\x00\x00\x00\x00\x0cTIT2\x00\x00\x00\x01\x00\x00A\x00Z")
	tiff := make([]byte, 26)
	copy(tiff, "II")
	le.PutUint16(tiff[2:4], 42)
	le.PutUint32(tiff[4:8], 8)
	le.PutUint16(tiff[8:10], 1)
	le.PutUint16(tiff[10:12], 256)
	le.PutUint16(tiff[12:14], 3)
	le.PutUint32(tiff[14:18], 1)
	le.PutUint16(tiff[18:20], 42)
	midi := []byte("MThd\x00\x00\x00\x06\x00\x00\x00\x01\x00\x60MTrk\x00\x00\x00\x04\x00\xff\x2f\x00")
	psd := make([]byte, 43)
	copy(psd, "8BPS")
	be.PutUint16(psd[4:6], 1)
	be.PutUint16(psd[12:14], 3)
	be.PutUint32(psd[14:18], 2)
	be.PutUint32(psd[18:22], 3)
	be.PutUint16(psd[22:24], 8)
	be.PutUint16(psd[24:26], 3)
	seven := make([]byte, 35)
	copy(seven, []byte{0x37, 0x7a, 0xbc, 0xaf, 0x27, 0x1c, 0, 4})
	le.PutUint64(seven[12:20], 1)
	le.PutUint64(seven[20:28], 2)
	copy(seven[33:], "xy")
	nextCRC := crc32.ChecksumIEEE(seven[33:])
	le.PutUint32(seven[28:32], nextCRC)
	startCRC := crc32.ChecksumIEEE(seven[12:32])
	le.PutUint32(seven[8:12], startCRC)
	badTiff := bytes.Clone(tiff)
	le.PutUint32(badTiff[22:], 8)
	badID3 := bytes.Clone(id3)
	badID3[10] = '!'
	badFLAC := bytes.Clone(flac)
	badFLAC[7] = 33
	badSeven := bytes.Clone(seven)
	badSeven[34] ^= 1
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		raw  []byte
		want any
		bad  [][]byte
	}{
		{"flac", savedFLACMeta, flac, al.Inputs{"streaminfo": al.Inputs{"min_block_samples": int64(16), "max_block_samples": int64(32), "min_frame_bytes": int64(0), "max_frame_bytes": int64(0), "sample_rate": int64(44100), "channels": int64(2), "bits_per_sample": int64(16), "total_samples": int64(99)}, "blocks": []any{al.Inputs{"type": int64(0), "offset": int64(4), "bytes": int64(34), "last": true}}, "remaining_bytes": int64(1)}, [][]byte{badFLAC, flac[:41]}},
		{"id3", savedID3Frames, id3, al.Inputs{"major": int64(3), "tag_bytes": int64(12), "padding_bytes": int64(1), "remaining_bytes": int64(1), "frames": []any{al.Inputs{"id": "TIT2", "offset": int64(10), "bytes": int64(1)}}}, [][]byte{badID3, id3[:21]}},
		{"tiff", savedTIFFIFDs, tiff, al.Inputs{"endian": "little", "ifds": []any{al.Inputs{"offset": int64(8), "fields": []any{al.Inputs{"tag": int64(256), "type": int64(3), "count": int64(1), "bytes": int64(2), "value_offset": nil}}}}}, [][]byte{badTiff, tiff[:23]}},
		{"midi", savedMIDITracks, midi, al.Inputs{"format": int64(0), "timing": al.Inputs{"kind": "ppqn", "ticks_per_quarter": int64(96)}, "tracks": []any{al.Inputs{"ordinal": int64(0), "offset": int64(14), "bytes": int64(4)}}}, [][]byte{midi[:len(midi)-1], append(bytes.Clone(midi), 0)}},
		{"psd", savedPSDSections, psd, al.Inputs{"width": int64(3), "height": int64(2), "channels": int64(3), "depth": int64(8), "color_mode": int64(3), "compression": int64(0), "sections": []any{al.Inputs{"section": "color_mode_data", "offset": int64(30), "bytes": int64(0)}, al.Inputs{"section": "image_resources", "offset": int64(34), "bytes": int64(0)}, al.Inputs{"section": "layer_mask_info", "offset": int64(38), "bytes": int64(0)}, al.Inputs{"section": "image_data", "offset": int64(40), "bytes": int64(3)}}}, [][]byte{psd[:39], append(bytes.Clone(psd[:26]), 0xff, 0xff, 0xff, 0xff)}},
		{"7z", saved7zHeader, seven, al.Inputs{"version_minor": int64(4), "next_header_offset": int64(33), "next_header_bytes": int64(2), "start_header_crc32": int64(startCRC), "next_header_crc32": int64(nextCRC)}, [][]byte{badSeven, append(bytes.Clone(seven), 0)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.f(t.Context(), metaInput(tc.raw))
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.f(t.Context(), metaInput(bad)); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.f(ctx, metaInput(tc.raw)); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
