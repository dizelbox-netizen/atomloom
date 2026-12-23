package std

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func containerInput(b []byte) al.Inputs {
	return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)}
}
func TestSavedContainerBatch(t *testing.T) {
	gif, _ := hex.DecodeString("47494638396101000100800000000000ffffff2c00000000010001000002024401003b")
	ico := make([]byte, 30)
	copy(ico, []byte{0, 0, 1, 0, 1, 0, 1, 1, 0, 0, 1, 0, 32, 0, 8, 0, 0, 0, 22, 0, 0, 0})
	copy(ico[22:], "\x89PNG\r\n\x1a\n")
	ogg := make([]byte, 29)
	copy(ogg, "OggS")
	ogg[5] = 6
	ogg[6] = 255
	ogg[26] = 1
	ogg[27] = 1
	ogg[28] = 7
	crc := savedOggCRC(ogg)
	binary.LittleEndian.PutUint32(ogg[22:], crc)
	pcap := make([]byte, 43)
	copy(pcap, []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0})
	binary.LittleEndian.PutUint32(pcap[16:20], 4)
	binary.LittleEndian.PutUint32(pcap[20:24], 1)
	binary.LittleEndian.PutUint32(pcap[24:28], 0xffffffff)
	binary.LittleEndian.PutUint32(pcap[28:32], 999999)
	binary.LittleEndian.PutUint32(pcap[32:36], 3)
	binary.LittleEndian.PutUint32(pcap[36:40], 5)
	copy(pcap[40:], "abc")
	cpio := []byte(cpioTestMember("z", 0100644, 1, "x") + cpioTestMember("a", 0100644, 1, "y") + cpioTestMember("TRAILER!!!", 0, 1, ""))
	badOgg := bytes.Clone(ogg)
	badOgg[28] ^= 1
	badPcap := bytes.Clone(pcap)
	binary.LittleEndian.PutUint32(badPcap[28:32], 1000000)
	badIco := bytes.Clone(ico)
	badIco[18] = 21
	sumx := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	sumy := fmt.Sprintf("%x", sha256.Sum256([]byte("y")))
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"gif", savedGIFFrames, containerInput(gif), al.Inputs{"version": "89a", "width": int64(1), "height": int64(1), "frames": []any{al.Inputs{"ordinal": int64(0), "left": int64(0), "top": int64(0), "width": int64(1), "height": int64(1), "delay_centiseconds": int64(0), "disposal": int64(0), "transparent_index": nil, "interlaced": false, "compressed_bytes": int64(2)}}}, []al.Inputs{containerInput(gif[:len(gif)-1]), containerInput(append(bytes.Clone(gif), 0))}},
		{"ico", savedICODirectory, containerInput(ico), []any{al.Inputs{"ordinal": int64(0), "width": int64(1), "height": int64(1), "colors": int64(0), "planes": int64(1), "bits_per_pixel": int64(32), "offset": int64(22), "bytes": int64(8), "kind": "png"}}, []al.Inputs{containerInput(badIco), containerInput(ico[:29])}},
		{"ogg", savedOggPages, containerInput(ogg), []any{al.Inputs{"ordinal": int64(0), "offset": int64(0), "serial": int64(0), "sequence": int64(0), "granule_le_hex": "ff00000000000000", "continued": false, "bos": true, "eos": true, "segments": int64(1), "payload_bytes": int64(1), "crc32": int64(crc)}}, []al.Inputs{containerInput(badOgg), containerInput(ogg[:28])}},
		{"pcap", savedPCAPRecords, containerInput(pcap), al.Inputs{"resolution": "microseconds", "snaplen": int64(4), "link_type": int64(1), "records": []any{al.Inputs{"ordinal": int64(0), "seconds": int64(0xffffffff), "fraction": int64(999999), "captured_bytes": int64(3), "original_bytes": int64(5)}}}, []al.Inputs{containerInput(badPcap), containerInput(pcap[:42])}},
		{"a85", savedASCII85, al.Inputs{"text": "<~z!!~>"}, "AAAAAAA=", []al.Inputs{{"text": "<~!~>"}, {"text": "<~uz~>"}, {"text": "<~uuuuu~>"}, {"text": "<~z~>extra"}}},
		{"cpio", savedCPIOManifest, containerInput(cpio), []any{al.Inputs{"path": "a", "kind": "file", "bytes": int64(1), "sha256": sumy}, al.Inputs{"path": "z", "kind": "file", "bytes": int64(1), "sha256": sumx}}, []al.Inputs{containerInput(cpio[:len(cpio)-1]), containerInput(append(bytes.Clone(cpio), 1))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.f(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.f(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.f(ctx, tc.in); e == nil || got != nil {
				t.Fatalf("canceled accepted")
			}
		})
	}
}
