package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebDeclarationsFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"html.project_select_optgroup_ranges", `{"html":"<select id=s><option>A</option><optgroup label=One><option>B</option><option>C</option></optgroup><optgroup label=Two disabled><option>D</option></optgroup></select>","select_id":"s"}`, `[{"ordinal":1,"label":"One","disabled_authored":false,"start":1,"end_exclusive":3},{"ordinal":2,"label":"Two","disabled_authored":true,"start":3,"end_exclusive":4}]`, `{"html":"<select id=s></select><p id=s></p>","select_id":"s"}`},
		{"html.project_authored_image_dimensions", `{"html":"<img width=120 height=0><img height=44><img>"}`, `[{"ordinal":1,"width":120,"height":0},{"ordinal":2,"width":null,"height":44},{"ordinal":3,"width":null,"height":null}]`, `{"html":"<img width=\"12px\">"}`},
		{"openapi.project_saved_parameter_serialization", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[{\"name\":\"a\",\"in\":\"query\"},{\"name\":\"h\",\"in\":\"header\"}],\"get\":{\"parameters\":[{\"name\":\"a\",\"in\":\"query\",\"style\":\"pipeDelimited\",\"explode\":false},{\"name\":\"id\",\"in\":\"path\"}]}}}}","method":"GET","path":"/r"}`, `[{"name":"a","in":"query","style":"pipeDelimited","explode":false,"source":"operation"},{"name":"h","in":"header","style":"simple","explode":false,"source":"path_item"},{"name":"id","in":"path","style":"simple","explode":false,"source":"operation"}]`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[],\"get\":{\"parameters\":[{\"name\":\"x\",\"in\":\"path\",\"style\":\"form\"}]}}}}","method":"GET","path":"/r"}`},
		{"openapi.project_named_scalar_enum", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"State\":{\"type\":\"integer\",\"enum\":[-2,0,9223372036854775807]}}}}","name":"State"}`, `{"type":"integer","values":[-2,0,9223372036854775807]}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"State\":{\"type\":\"integer\",\"enum\":[1,1]}}}}","name":"State"}`},
		{"http.project_saved_csp_directive_shape", `{"values":["default-src 'none'; img-src https://example.invalid; img-src 'self'","sandbox"]}`, `[{"field_ordinal":1,"directive":"default-src","value_token_count":1,"repeated":false},{"field_ordinal":1,"directive":"img-src","value_token_count":1,"repeated":false},{"field_ordinal":1,"directive":"img-src","value_token_count":1,"repeated":true},{"field_ordinal":2,"directive":"sandbox","value_token_count":0,"repeated":false}]`, `{"values":["default-src a, img-src b"]}`},
		{"http.audit_saved_age_progression", `{"observations":[{"tick":0,"age":3},{"tick":5,"age":8},{"tick":7,"age":9},{"tick":8,"age":2},{"tick":10,"age":8}]}`, `[{"ordinal":1,"relation":"initial"},{"ordinal":2,"relation":"equal_elapsed"},{"ordinal":3,"relation":"slower"},{"ordinal":4,"relation":"decrease"},{"ordinal":5,"relation":"faster"}]`, `{"observations":[{"tick":1,"age":1},{"tick":1,"age":2}]}`},
	} {
		t.Run(x.op, func(t *testing.T) {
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
				t.Fatalf("got %v want %v error %v", got, want, e)
			}
			bad, e := al.Decode([]byte(x.bad))
			if e != nil {
				t.Fatal(e)
			}
			if got, e := c.Invoke(t.Context(), x.op+"@1.0.0", bad.(al.Inputs), al.Limits{}); got != nil || e == nil {
				t.Fatal("whole refusal", got, e)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := c.Invoke(ctx, x.op+"@1.0.0", v.(al.Inputs), al.Limits{}); got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("whole cancel", got, e)
			}
		})
	}
}
