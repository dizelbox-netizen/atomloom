package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedBrowserStructureFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_select_option_labels", `{"html":"<select id=\"s\"><option value=\"ignored\">First</option><optgroup label=\"Group\" disabled><option label=\"Second\" selected>Other</option></optgroup></select>","id":"s"}`, `[{"ordinal":1,"label":"First","group_label":null,"selected_attribute":false,"disabled_attribute":false,"group_disabled_attribute":false},{"ordinal":2,"label":"Second","group_label":"Group","selected_attribute":true,"disabled_attribute":false,"group_disabled_attribute":true}]`},
		{"html.project_details_disclosures", `{"html":"<details open><summary>Outer</summary><details><summary>Inner</summary></details></details><details></details>"}`, `[{"ordinal":1,"parent_ordinal":null,"summary":"Outer","open_attribute":true},{"ordinal":2,"parent_ordinal":1,"summary":"Inner","open_attribute":false},{"ordinal":3,"parent_ordinal":null,"summary":null,"open_attribute":false}]`},
		{"html.project_landmark_paths", `{"html":"<main><nav aria-label=\"Top\"><div role=\"region\" aria-label=\"Info\"></div></nav><aside role=\"presentation\"></aside></main>"}`, `[{"ordinal":1,"parent_ordinal":null,"tag":"main","role":"main","explicit_role":false,"authored_label":null},{"ordinal":2,"parent_ordinal":1,"tag":"nav","role":"navigation","explicit_role":false,"authored_label":"Top"},{"ordinal":3,"parent_ordinal":2,"tag":"div","role":"region","explicit_role":true,"authored_label":"Info"}]`},
		{"html.audit_local_fragment_targets", `{"html":"<a href=\"#x\">A</a><a href=\"#missing\">B</a><a href=\"#dup\">C</a><a href=\"#\">D</a><p id=\"x\"></p><i id=\"dup\"></i><b id=\"dup\"></b>"}`, `{"fragment_links":4,"unique_target":1,"missing_target":1,"ambiguous_target":1,"empty_fragment":1}`},
		{"html.compare_form_control_shapes", `{"before":"<form id=\"f\"><input name=\"a\"><input name=\"a\"><input name=\"b\" required></form>","after":"<form id=\"f\"><input name=\"b\"><input name=\"a\"><input name=\"a\" value=\"ignored\"></form>","form_id":"f"}`, `{"shared":2,"before_only":1,"after_only":1,"same_shape_multiset":false}`},
		{"html.project_navigation_link_groups", `{"html":"<nav aria-label=\"Parent\"><a href=\"#about\">About</a><nav><a href=\"/nested\">Nested</a></nav><a href=\"\">Empty</a></nav><a href=\"/ignore\">Ignored</a>"}`, `[{"ordinal":1,"parent_ordinal":null,"authored_label":"Parent","links":[{"label":"About","href":"#about"},{"label":"Empty","href":""}]},{"ordinal":2,"parent_ordinal":1,"authored_label":null,"links":[{"label":"Nested","href":"/nested"}]}]`},
	} {
		in, e := al.Decode([]byte(x.in))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode([]byte(x.want))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", in.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedBrowserStructureRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedOptions, al.Inputs{"html": `<select id="s"></select><div id="s"></div>`, "id": "s"}, al.Conflict},
		{projectSavedDisclosures, al.Inputs{"html": "<details><summary>A</summary><summary>B</summary></details>"}, al.Conflict},
		{projectSavedLandmarks, al.Inputs{"html": "<main>\x00</main>"}, al.Invalid},
		{auditSavedLocalFragments, al.Inputs{"html": `<a href="#` + strings.Repeat("x", 513) + `">x</a>`}, al.Limit},
		{compareSavedForms, al.Inputs{"before": `<form id="s"></form>`, "after": "<p/>", "form_id": "s"}, al.Invalid},
		{projectSavedNavigation, al.Inputs{"html": `<nav><a href="` + strings.Repeat("x", 2049) + `">x</a></nav>`}, al.Limit},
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
