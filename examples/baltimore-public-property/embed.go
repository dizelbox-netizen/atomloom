package baltimorepublicproperty

import _ "embed"

//go:embed flow.loom
var formula string

func Formula() string { return formula }
