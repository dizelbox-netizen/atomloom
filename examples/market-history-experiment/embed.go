package markethistoryexperiment

import "embed"

//go:embed *.loom input.json
var fixtures embed.FS

// The caller supplies one fixed crate identifier from the closed Gallery map.
// No user path, external data, filesystem write, or execution occurs here.
func Fixture(name string) func() (string, string) {
	return func() (string, string) {
		a, err := fixtures.ReadFile(name + ".loom")
		if err != nil {
			return "", ""
		}
		b, err := fixtures.ReadFile("input.json")
		if err != nil {
			return "", ""
		}
		return string(a), string(b)
	}
}
