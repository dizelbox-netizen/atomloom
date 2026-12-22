package std

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDecodeGitStatusV1ZExactClosedProfile(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	encode := base64.StdEncoding.EncodeToString
	run := func(raw string) (any, error) {
		return c.Invoke(t.Context(), "git.decode_status_v1_z@1.0.0", al.Inputs{"data": encode([]byte(raw))}, al.Limits{})
	}
	row := func(x, y, kind, path string, old any, s, u bool) al.Inputs {
		return al.Inputs{"index": x, "worktree": y, "kind": kind, "path": path, "original_path": old, "staged": s, "unstaged": u}
	}
	original := "old \r\nфайл"
	target := "folder/-new\t -> \nфайл"
	valid := "MM both\x00R  " + target + "\x00" + original + "\x00 C copy\x00source\x00D  recreated\x00?? recreated\x00UU unresolved\x00!! ignored\x00"
	want := []any{row("M", "M", "tracked", "both", nil, true, true), row("R", " ", "rename", target, original, true, false),
		row(" ", "C", "copy", "copy", "source", false, true), row("D", " ", "tracked", "recreated", nil, true, false),
		row("?", "?", "untracked", "recreated", nil, false, false), row("U", "U", "unmerged", "unresolved", nil, false, false),
		row("!", "!", "ignored", "ignored", nil, false, false)}
	if got, e := run(valid); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if got, e := run(""); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"?? no trailing NUL", "R  new\x00", "R  same\x00same\x00", "?? \x00",
		"?? /root\x00", "?? first//second\x00", "?? ./child\x00", "?? first/../child\x00",
		"?? ctrl\x1b\x00", "?? raw\xff\x00", "?? 𐍈\x00\x00", "ZZ path\x00", "RR path\x00old\x00",
		"## main\x00", "? v2\x00", "?? delimiter\x00M  late tail"} {
		if got, e := run(bad); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(bad, got, e)
		}
	}
	for _, bad := range []string{"?? " + strings.Repeat("a", gitStatusPathBytes+1) + "\x00",
		strings.Repeat("x", gitStatusBytes+1), strings.Repeat("?? a\x00", gitStatusRows+1),
		strings.Repeat("?? "+strings.Repeat("\t", 250)+"\x00", 900)} {
		if got, e := run(bad); got != nil || !al.Is(e, al.Limit) {
			t.Fatal(len(bad), got, e)
		}
	}
	long := make([]string, gitStatusRows)
	for i := range long {
		long[i] = fmt.Sprintf("?? generated-%d\x00", i)
	}
	if got, e := run(strings.Join(long, "")); e != nil || len(got.([]any)) != gitStatusRows {
		t.Fatal(e)
	}
	if got, e := c.Invoke(t.Context(), "git.decode_status_v1_z@1.0.0", al.Inputs{"data": "Pz8gZm9vAA==\n"}, al.Limits{}); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := decodeGitStatusV1Z(ctx, al.Inputs{"data": ""}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
