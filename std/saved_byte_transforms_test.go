package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedByteTransforms(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, x := range []struct{ name, good, bad, expected string }{
		{"apply_saved_byte_splices", `{"data":"YWJjZA==","edits":[{"start":1,"end":3,"data":"WFk="},{"start":4,"end":4,"data":"IQ=="}]}`, `{"data":"YWJjZA==","edits":[{"start":1,"end":3,"data":"WFk="},{"start":2,"end":4,"data":""}]}`, `"YVhZZCE="`},
		{"slice_saved_byte_ranges", `{"data":"YWJjZA==","ranges":[{"start":1,"end":3},{"start":4,"end":4},{"start":1,"end":3}]}`, `{"data":"YWJjZA==","ranges":[{"start":1,"end":3},{"start":4,"end":5}]}`, `[{"start":1,"end":3,"data":"YmM="},{"start":4,"end":4,"data":""},{"start":1,"end":3,"data":"YmM="}]`},
		{"encode_fixed_integer_words", `{"values":["-32768","258"],"width":2,"signed":true,"endian":"little"}`, `{"values":["0","32768"],"width":2,"signed":true,"endian":"little"}`, `"AIACAQ=="`},
		{"encode_uvarint_stream", `{"values":["0","127","128","300"]}`, `{"values":["0","01"]}`, `"AH+AAawC"`},
		{"pack_set_bit_ordinals", `{"byte_count":2,"positions":[9,7,0]}`, `{"byte_count":2,"positions":[9,7,9]}`, `"gQI="`},
		{"unpack_set_bit_ordinals", `{"data":"gQI="}`, `{"data":"gQJ="}`, `[0,7,9]`},
	} {
		t.Run(x.name, func(t *testing.T) {
			decode := func(s string) any {
				v, e := al.Decode([]byte(s))
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
			run := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, "binary."+x.name+"@1.0.0", decode(s).(al.Inputs), al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			if got, e := run(t.Context(), x.good); e != nil || !reflect.DeepEqual(got, decode(x.expected)) {
				t.Fatalf("got %#v want %s err=%v", got, x.expected, e)
			}
			if got, e := run(t.Context(), x.bad); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("accepted invalid %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := run(ctx, x.good); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("accepted canceled %v %v", got, e)
			}
		})
	}
	dense := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xff", 1025)))
	if got, e := c.Invoke(t.Context(), "binary.unpack_set_bit_ordinals@1.0.0", al.Inputs{"data": dense}, al.Limits{Steps: 2, Bytes: 2 << 20}); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("dense cap: %#v %v", got, e)
	}
	if got, e := c.Invoke(t.Context(), "binary.encode_fixed_integer_words@1.0.0", al.Inputs{"values": []any{"18446744073709551615"}, "width": int64(8), "signed": false, "endian": "big"}, al.Limits{Steps: 2, Bytes: 2 << 20}); e != nil || got != "//////////8=" {
		t.Fatalf("unsigned max: %#v %v", got, e)
	}
}
