package packs_test

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestHubPinnedSearch(t *testing.T) {
	l := packs.New(std.Registry().Snapshot())
	b := bundle(t, "sample@1.0.0", map[string]al.Formula{
		"sample.Value@2.0.0": constant(2), "sample.value@1.0.0": constant(1),
	})
	pin := fmt.Sprintf("%x", sha256.Sum256(b))
	for _, malformed := range []string{pin[:16], strings.ToUpper(pin), pin + "00", ""} {
		if err := l.InstallPinned(b, malformed); !al.Is(err, al.Invalid) {
			t.Fatalf("malformed pin: %v", err)
		}
	}
	if err := l.InstallPinned(append(append([]byte(nil), b...), ' '), pin); !al.Is(err, al.Conflict) || len(l.Search(packs.Query{})) != 0 {
		t.Fatalf("tamper check: %v", err)
	}
	if err := l.InstallPinned(b, pin); err != nil {
		t.Fatal(err)
	}
	all := l.Search(packs.Query{Text: "VALUE"})
	if len(all) != 2 || all[0].Key != "sample.Value@2.0.0" || all[1].Key != "sample.value@1.0.0" || all[1].ManifestSHA256 != pin || all[1].Hash == pin {
		t.Fatalf("search returned %+v", all)
	}
	if got := l.Search(packs.Query{Pack: "sample@1.0.0", Version: "2.0.0"}); len(got) != 1 || got[0] != all[0] {
		t.Fatalf("filtered search %+v", got)
	}
	if len(l.Search(packs.Query{Pack: "sample@2.0.0"})) != 0 || len(l.Search(packs.Query{Version: "3.0.0"})) != 0 || len(l.Search(packs.Query{Text: "absent"})) != 0 {
		t.Fatal("no-match filter yielded a match")
	}
	if err := l.InstallPinned(b, pin); !al.Is(err, al.Conflict) || len(l.Catalog()) != 2 {
		t.Fatalf("duplicate changed catalog: %v", err)
	}
}
