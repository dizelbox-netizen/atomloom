package tuneintliteral

import _ "embed"

//go:embed incumbent.json
var incumbent string

//go:embed request.json
var request string

// EditorFixture matches the fixed reviewed synthetic source and pins in README.md.
func EditorFixture() map[string]string {
	return map[string]string{
		"incumbent": incumbent, "request": request,
		"expected_file":           "542aed2e2be5e363e7a51ed3c861d8d57e28752ba8629cebdae6052cee59fbbf",
		"expected_incumbent_plan": "179a4f25fa7d7c246669bb045b6614574c7593ec7b80561e90dd2d899ee5979e",
	}
}
