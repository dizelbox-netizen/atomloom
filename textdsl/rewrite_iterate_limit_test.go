package textdsl

import (
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRewriteIterateLimitOnlyTokenBytes(t *testing.T) {
	const raw = "loom 1; formula exact; input state: object;\r\n" +
		"iterate loop limit # до числа 4\r\n 4 # после числа 4\r\n then local.round@1.0.0(state=$inputs.state); # 4\r\n" +
		"output out=$steps.loop;\r\n"
	for _, to := range []int{1, 64} {
		got, e := RewriteIterateLimit([]byte(raw), "loop", 4, to)
		want := strings.Replace(raw, " 4 # после", " "+map[int]string{1: "1", 64: "64"}[to]+" # после", 1)
		if e != nil || string(got) != want {
			t.Fatal("wrong exact splice", e)
		}
	}
	for _, to := range []int{0, 65, 4} {
		if got, e := RewriteIterateLimit([]byte(raw), "loop", 4, to); !al.Is(e, al.Invalid) || got != nil {
			t.Fatal("bad new limit accepted", to, e)
		}
	}
	if got, e := RewriteIterateLimit([]byte(raw), "loop", 3, 10); !al.Is(e, al.Conflict) || got != nil {
		t.Fatal("bad prior limit accepted", e)
	}
}
