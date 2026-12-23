package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebMetadataFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_open_graph_images", `{"html":"<head><meta property=\"og:image\" content=\"/first\"><meta property=\"og:image:width\" content=\"320\"><meta property=\"og:image:alt\" content=\"\"><meta property=\"og:image\" content=\"/second\"><meta property=\"og:image:type\" content=\"IMAGE/PNG\"></head>"}`, `[{"href":"/first","width":320,"height":null,"alt":"","media_type":null},{"href":"/second","width":null,"height":null,"alt":null,"media_type":"image/png"}]`},
		{"html.project_head_icon_candidates", `{"html":"<head><link rel=\"shortcut ICON\" href=\"/one\" sizes=\"32x16 64X64\" type=\"IMAGE/PNG\"><link rel=\"mask-icon\" href=\"/two\" sizes=\"any\"></head>"}`, `[{"relation":"icon","href":"/one","media_type":"image/png","sizes":[{"width":32,"height":16},{"width":64,"height":64}],"any_size":false},{"relation":"mask-icon","href":"/two","media_type":null,"sizes":[],"any_size":true}]`},
		{"html.project_authored_refresh_metadata", `{"html":"<head><meta http-equiv=\"Refresh\" content=\" 05; URL=/target?x=1\"><meta http-equiv=\"refresh\" content=\"0\"></head>"}`, `[{"delay_seconds":5,"authored_target":"/target?x=1"},{"delay_seconds":0,"authored_target":null}]`},
		{"http.decode_saved_hsts_directives", `{"values":["max-age=9223372036854775807; includeSubDomains; preload"]}`, `{"max_age_seconds":9223372036854775807,"include_subdomains":true,"preload_token":true}`},
		{"xml.join_leaf_text_by_sibling_key", `{"text":"<r><i><id>0001</id><value/></i><i><id>0002</id><value>A &amp; B</value></i></r>","parent":{"local":"i","namespace":""},"key":{"local":"id","namespace":""},"value":{"local":"value","namespace":""}}`, `[{"key":"0001","text":""},{"key":"0002","text":"A & B"}]`},
		{"openapi.audit_declared_required_response_headers", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-One\":{\"required\":true},\"X-Two\":{\"required\":true},\"X-Optional\":{}}}}}}}}","method":"GET","path":"/a","status_selector":"200","observed_names":["X-ONE","x-one","x-optional","other"]}`, `{"required":2,"required_present":1,"required_missing":1,"optional_present":1,"unlisted_names":1,"all_required_present":false}`},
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
func TestSavedWebMetadataRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedOGImages, al.Inputs{"html": `<head><meta property="og:image:width" content="20"></head>`}, al.Invalid},
		{projectSavedHeadIcons, al.Inputs{"html": `<head><link rel=icon href=/f sizes="any 32x32"></head>`}, al.Conflict},
		{projectSavedRefresh, al.Inputs{"html": `<head><meta http-equiv=refresh content="-1"></head>`}, al.Invalid},
		{decodeSavedHSTS, al.Inputs{"values": []any{"max-age=1; MAX-AGE=2"}}, al.Conflict},
		{joinSavedSiblingLeaves, al.Inputs{"text": "<i><k>a</k><k>b</k><v/></i>", "parent": al.Inputs{"local": "i", "namespace": ""}, "key": al.Inputs{"local": "k", "namespace": ""}, "value": al.Inputs{"local": "v", "namespace": ""}}, al.Conflict},
		{auditSavedRequiredResponseHeaders, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"200":{"headers":{"X-Test":{"required":true}}}}}}}}`, "method": "GET", "path": "/", "status_selector": "200", "observed_names": []any{"x-test: captured value"}}, al.Invalid},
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
