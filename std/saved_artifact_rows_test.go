package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedArtifactRows(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	header := "text data bss dec hex filename\n"
	tree := "100644 blob " + strings.Repeat("a", 40) + "\tdemo"
	for _, x := range []struct{ name, valid, invalid, want string }{
		{"build.decode_saved_berkeley_size", header + "16 2 3 21 15 demo", header + "16 2 3 22 16 demo", `[{"ordinal":0,"text_bytes":16,"data_bytes":2,"bss_bytes":3,"total_bytes":21}]`},
		{"build.decode_saved_stack_usage", "demo.c:2:3:func\t64\tdynamic,bounded", "demo.c:2:3:func\t64\tbounded", `[{"ordinal":0,"source_line":2,"source_column":3,"bytes":64,"kind":"dynamic,bounded"}]`},
		{"build.decode_saved_posix_nm", "sym T a 0\r\nsecond U", "sym T 8000000000000000", `[{"ordinal":0,"type":"T","address":10,"size_bytes":0},{"ordinal":1,"type":"U","address":null,"size_bytes":null}]`},
		{"git.decode_saved_numstat", "0\t2\tdemo\n-\t-\tsecond", "-\t0\tdemo", `[{"ordinal":0,"binary":false,"added":0,"deleted":2},{"ordinal":1,"binary":true,"added":null,"deleted":null}]`},
		{"git.decode_saved_name_status", "R075\tdemo\tsecond\nM\tdemo", "R101\tdemo\tsecond", `[{"ordinal":0,"status":"R","score_percent":75,"path_count":2},{"ordinal":1,"status":"M","score_percent":null,"path_count":1}]`},
		{"git.decode_saved_ls_tree", tree + "\n160000 commit " + strings.Repeat("b", 64) + "\tsecond", "160000 blob " + strings.Repeat("b", 64) + "\tdemo", `[{"ordinal":0,"mode":"100644","object_kind":"blob"},{"ordinal":1,"mode":"160000","object_kind":"commit"}]`},
	} {
		t.Run(x.name, func(t *testing.T) {
			run := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, x.name+"@1.0.0", al.Inputs{"text": s}, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(x.want))
			if e != nil {
				t.Fatal(e)
			}
			if got, e := run(t.Context(), x.valid); e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v err=%v", got, want, e)
			}
			late := x.invalid
			if !strings.HasPrefix(late, header) {
				late = x.valid + "\n" + late
			} else {
				late = x.valid + "\n" + strings.TrimPrefix(late, header)
			}
			for _, s := range []string{x.invalid, late, x.valid + "\r", x.valid + "\n\x00"} {
				if got, e := run(t.Context(), s); got != nil || !al.Is(e, al.Invalid) {
					t.Fatalf("accepted invalid: %v %v", got, e)
				}
			}
			if got, e := run(t.Context(), strings.Repeat("x", 128<<10+1)); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("accepted cap: %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := run(ctx, x.valid); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("accepted canceled: %v %v", got, e)
			}
		})
	}
}
