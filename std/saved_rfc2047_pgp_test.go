package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave47(t *testing.T) {
	armor := "-----BEGIN PGP MESSAGE-----\n\nMTIzNDU2Nzg5\n=Ic8C\n-----END PGP MESSAGE-----\n"
	words := "=?UTF-8?B?0LTQvtC8?="
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave47WordsRead, al.Inputs{"text": words}, "дом", al.Inputs{"text": "=?UTF-8?B?AB==?="}},
		{savedWave47WordsWrite, al.Inputs{"value": "дом"}, words, al.Inputs{"value": "a\nb"}},
		{savedWave47ArmorRead, al.Inputs{"text": armor}, "MTIzNDU2Nzg5", al.Inputs{"text": "-----BEGIN PGP MESSAGE-----\n\nMTIzNDU2Nzg5\n=AAAA\n-----END PGP MESSAGE-----\n"}},
		{savedWave47ArmorWrite, al.Inputs{"data": "MTIzNDU2Nzg5"}, armor, al.Inputs{"data": ""}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, bad := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(ctx, tc.in); e == nil || v != nil {
			t.Fatal("accepted canceled input")
		}
	}
}
