package serviceartifact

import (
	"encoding/base64"
	"testing"
)

func TestStrictServiceTransportAndUnicode(t *testing.T) {
	for _, s := range []string{`{"s":"\ud83d\ude00","literal":"�","backslash":"\\ud800"}`, `{"s":"😀","hash":"#"}`} {
		if !scalarStrings(s, false) {
			t.Fatal("valid Unicode denied", s)
		}
		got, e := DecodeTransport(base64.StdEncoding.EncodeToString([]byte(s)), len(s))
		if e != nil || got != s {
			t.Fatal(got, e)
		}
	}
	if !scalarStrings("loom 1; # \"\\ud800\noutput value=\"\\uD83D\\uDE00\"; output slash=\"\\\\uD800\";", true) {
		t.Fatal("comment escaped literal or pair refused")
	}
	for _, s := range []string{`{"x":"\ud800"}`, `{"x":"\udc00"}`, `{"x":"\ud800\u0041"}`, `{"x":"\ud800\\udc00"}`, `{"\udc00":1}`, `{"x":"\ud83d\ud83d"}`, string([]byte{0xff})} {
		if scalarStrings(s, false) {
			t.Fatal("invalid scalar accepted", s)
		}
	}
	if scalarStrings(`loom 1; output x="\ud800";`, true) {
		t.Fatal("invalid DSL literal accepted")
	}
	for _, s := range []string{"e31=", "e30=\n", "e30= ", "_w==", "/w==", "A==="} {
		if _, e := DecodeTransport(s, 256); e == nil {
			t.Fatal("bad transport accepted", s)
		}
	}
	if _, e := DecodeTransport(base64.StdEncoding.EncodeToString([]byte("abc")), 2); e == nil {
		t.Fatal("decoded bound bypass")
	}
}
