package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave46(t *testing.T) {
	pem := "-----BEGIN TEST OBJECT-----\nMAA=\n-----END TEST OBJECT-----\n"
	blocks := []any{al.Inputs{"label": "TEST OBJECT", "data_base64": "MAA="}}
	data := "data:application/octet-stream;base64,AAH/"
	doc := al.Inputs{"media_type": "application/octet-stream", "data_base64": "AAH/"}
	ext := "UTF-8'ru'%D0%B4%D0%BE%D0%BC.pdf"
	extdoc := al.Inputs{"language": "ru", "value": "дом.pdf"}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave46PEMRead, al.Inputs{"text": pem}, blocks, al.Inputs{"text": "-----BEGIN TEST OBJECT-----\nMAA=\n-----END BAD-----\n"}},
		{savedWave46PEMWrite, al.Inputs{"blocks": blocks}, pem, al.Inputs{"blocks": []any{al.Inputs{"label": "BAD--LABEL", "data_base64": "MAA="}}}},
		{savedWave46DataRead, al.Inputs{"text": data}, doc, al.Inputs{"text": "data:text/plain;base64,AB=="}},
		{savedWave46DataWrite, al.Inputs{"document": doc}, data, al.Inputs{"document": al.Inputs{"media_type": "text/", "data_base64": ""}}},
		{savedWave46ExtRead, al.Inputs{"text": ext}, extdoc, al.Inputs{"text": "UTF-8''%FF"}},
		{savedWave46ExtWrite, al.Inputs{"document": extdoc}, ext, al.Inputs{"document": al.Inputs{"language": "RU", "value": "дом.pdf"}}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, input := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), input); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		c, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(c, tc.in); e == nil || v != nil {
			t.Fatal("accepted canceled input")
		}
	}
}
