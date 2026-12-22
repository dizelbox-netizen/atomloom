package main

import (
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioOptions(t *testing.T) {
	for _, tc := range []struct {
		args           []string
		addr, fragment string
	}{
		{[]string{"studio"}, "127.0.0.1:7071", ""},
		{[]string{"studio", "--addr", "127.0.0.1:0"}, "127.0.0.1:0", ""},
		{[]string{"studio", "--view", "catalog"}, "127.0.0.1:7071", "#catalog"},
		{[]string{"studio", "--view", "houses", "--addr", "127.0.0.1:0"}, "127.0.0.1:0", "#houses"},
		{[]string{"studio", "--addr", "127.0.0.1:0", "--view", "houses-prepared"}, "127.0.0.1:0", "#houses-prepared"},
	} {
		gotAddr, gotFragment, err := studioOptions(tc.args)
		if err != nil || gotAddr != tc.addr || gotFragment != tc.fragment {
			t.Fatalf("%v: got addr %q and fragment %q (%v)", tc.args, gotAddr, gotFragment, err)
		}
	}
	for _, args := range [][]string{
		nil, {"studio", "--view"}, {"studio", "--view", ""}, {"studio", "--view", "https://example.invalid"},
		{"studio", "--open", "catalog"}, {"studio", "--view", "catalog", "--view", "houses"},
		{"studio", "--addr", "127.0.0.1:7071", "--addr", "127.0.0.1:7072"},
	} {
		if addr, frag, err := studioOptions(args); !al.Is(err, al.Invalid) || addr != "" || frag != "" {
			t.Fatalf("%v: wanted rejection without address, got %q %q %v", args, addr, frag, err)
		}
	}
}
