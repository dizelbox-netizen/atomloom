package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebEvidenceFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"openapi.bind_saved_form_scalar_inputs", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/load\":{\"post\":{\"requestBody\":{\"content\":{\"application/x-www-form-urlencoded\":{\"schema\":{\"type\":\"object\",\"additionalProperties\":false,\"properties\":{\"id\":{\"type\":\"string\"},\"n\":{\"type\":\"integer\",\"format\":\"int64\"},\"ok\":{\"type\":\"boolean\"}},\"required\":[\"id\",\"n\"]}}}}}}}}","method":"POST","path":"/load","body":"id=0001&n=-9223372036854775808&ok=true"}`, `{"id":"0001","n":-9223372036854775808,"ok":true}`},
		{"http.decode_saved_server_timing", `{"values":["db;dur=1.125;desc=\"selected, not returned\", app;dur=0.001, idle"]}`, `[{"name":"db","duration_microseconds":1125,"description_present":true},{"name":"app","duration_microseconds":1,"description_present":false},{"name":"idle","duration_microseconds":null,"description_present":false}]`},
		{"http.normalize_saved_date_window", `{"date":["Thu, 01 Jan 1970 00:00:02 GMT"],"expires":["Thu, 01 Jan 1970 00:00:01 GMT"],"last_modified":["Thu, 01 Jan 1970 00:00:00 GMT"]}`, `{"date_unix":2,"expires_unix":1,"last_modified_unix":0,"expires_minus_date_seconds":-1,"date_minus_last_modified_seconds":2}`},
		{"html.project_selected_link_records", `{"html":"<nav><a href=\"/a\">Item <b>A</b></a><a href=\"#b\">Item B</a></nav><a href=\"/ignored\">Ignored</a>","selector":"nav > a"}`, `[{"ordinal":1,"href":"/a","text":"Item A"},{"ordinal":2,"href":"#b","text":"Item B"}]`},
		{"html.project_form_button_labels", `{"html":"<form id=\"s\"><button type=\"submit\" value=\"not returned\">Send</button><button disabled>Keep</button><button form=\"other\">Ignored</button></form>","form_id":"s"}`, `[{"ordinal":1,"label":"Send","declared_type":"submit","disabled_attribute":false},{"ordinal":2,"label":"Keep","declared_type":null,"disabled_attribute":true}]`},
		{"xml.group_leaf_text_by_qualified_attribute", `{"text":"<r xmlns:q=\"urn:q\"><a q:group=\"0001\">A</a><a q:group=\"b\">B</a><a q:group=\"0001\"/></r>","element":{"local":"a","namespace":""},"attribute":{"local":"group","namespace":"urn:q"}}`, `[{"key":"0001","texts":["A",""]},{"key":"b","texts":["B"]}]`},
	} {
		v, e := al.Decode([]byte(x.in))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode([]byte(x.want))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", v.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedWebEvidenceRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{bindSavedFormScalars, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"post":{"requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{"type":"object","additionalProperties":false,"properties":{"id":{"type":"string"}}}}}}}}}}`, "method": "POST", "path": "/", "body": "id=a&id=b"}, al.Conflict},
		{decodeSavedServerTiming, al.Inputs{"values": []any{"sample;dur=0.0001"}}, al.Invalid},
		{normalizeSavedDateWindow, al.Inputs{"date": []any{"Wed, 01 Jan 1970 00:00:00 GMT"}, "expires": []any{}, "last_modified": []any{}}, al.Invalid},
		{projectSavedSelectedLinks, al.Inputs{"html": "<p>not an anchor</p>", "selector": "p"}, al.Invalid},
		{projectSavedButtonLabels, al.Inputs{"html": `<form id="f"></form><div id="f"></div>`, "form_id": "f"}, al.Conflict},
		{groupSavedXMLLeafText, al.Inputs{"text": "<a><b/></a>", "element": al.Inputs{"local": "a", "namespace": ""}, "attribute": al.Inputs{"local": "g", "namespace": ""}}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
