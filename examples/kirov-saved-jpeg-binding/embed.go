package kirovsavedjpegbinding

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the editable bundle and exact, synthetic cards and JPEG.
func Fixture() (string, string) { return formula, sample }
