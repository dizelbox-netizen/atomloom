package std

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDigestSHA256Base64(t *testing.T) {
	const name = "digest.sha256_base64@1.0.0"
	r := new(al.Registry)
	if err := registerDigestBase64(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String}) {
		t.Fatal("unexpected binary digest descriptor")
	}
	check := func(data []byte) al.Inputs {
		t.Helper()
		wire := base64.StdEncoding.EncodeToString(data)
		got, err := c.Invoke(t.Context(), name, al.Inputs{"data": wire}, al.Limits{})
		sum := sha256.Sum256(data)
		want := al.Inputs{"bytes": int64(len(data)), "sha256": hex.EncodeToString(sum[:]), "sha256_base64": base64.StdEncoding.EncodeToString(sum[:])}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v %v, want %#v", got, err, want)
		}
		return got.(al.Inputs)
	}
	empty := check(nil)
	if empty["sha256"] != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatal("wrong empty SHA-256")
	}
	check([]byte("abc"))
	check([]byte{0xff}) // two padding bytes
	check([]byte{0, 0x80})
	a := check([]byte{0, 0xff, 0x80, 1, 0xfe, 10})
	b := check([]byte{0, 0xff, 0x80, 2, 0xfe, 10})
	if a["bytes"] != b["bytes"] || a["sha256"] == b["sha256"] {
		t.Fatal("same-length changed raw bytes missed")
	}
	all := make([]byte, digestBase64MaxBytes)
	for i := range all {
		all[i] = byte(i)
	}
	check(all) // exact cap, all 256 octets
	// Exact encoded length is identical when the raw length exceeds the cap
	// by one or two bytes: the padding-adjusted decoded check must enforce it.
	refuse := func(wire string, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"data": wire}, al.Limits{})
		var rejection *al.Error
		if got != nil || !errors.As(err, &rejection) || rejection.Code != code || strings.Contains(err.Error(), "private-digest-marker") {
			t.Fatalf("want atomic %s; got %#v %v", code, got, err)
		}
	}
	for _, s := range []string{"/w", "/x==", "AID=", "_w==", "/w=\n", "/w==\n", "/\nw==", " /w==", "/w== ", "/w==\t", "/w===", "====", "private-digest-marker", "\uFFFD", "/w\x00="} {
		refuse(s, al.Invalid)
	}
	for _, n := range []int{digestBase64MaxBytes + 1, digestBase64MaxBytes + 2, digestBase64MaxBytes + 3} {
		refuse(base64.StdEncoding.EncodeToString(make([]byte, n)), al.Limit)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := digestBase64(ctx, al.Inputs{"data": "/w=="}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled digest must not produce partial output")
	}
}
