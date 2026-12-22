package textdsl

import (
	"bytes"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRewireTransformItemsReferenceBytes(t *testing.T) {
	raw := []byte("loom 1;\r\nformula sample;\r\ninput prior:records;\r\ninput prior_old:records;\r\n" +
		"# items=$inputs.prior, keep me\r\n" +
		"transform change then local.clean@1.0.0(items = # $inputs.prior\r\n  $inputs.prior, description = \"$inputs.prior\");\r\n" +
		"let fake = local.clean@1.0.0(items = $inputs.prior);\r\noutput out=$steps.change;\r\n")
	needle := []byte("  $inputs.prior, description")
	want := bytes.Replace(raw, needle, []byte("  $inputs.prior_old, description"), 1)
	got, e := RewireTransformItemsReference(raw, "change", "$inputs.prior", "$inputs.prior_old")
	if e != nil || !bytes.Equal(want, got) {
		t.Fatal(string(got), e)
	}
	for _, tc := range [][3]string{
		{"fake", "$inputs.prior", "$inputs.prior_old"},
		{"change", "$inputs.prior_o", "$inputs.prior_old"},
		{"change", "$inputs.prior", "$inputs.prior"},
		{"change", "$inputs.prior", "$inputs.prior_old "},
		{"change", "$inputs.prior", "$inputs.prior.old"},
	} {
		if got, e := RewireTransformItemsReference(raw, tc[0], tc[1], tc[2]); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(tc, string(got), e)
		}
	}
}
