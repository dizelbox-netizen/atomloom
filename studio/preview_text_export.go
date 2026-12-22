package studio

import (
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	plainTextOutputKey = "plain_text_output"
	maxPlainTextBytes  = 256 << 10
)

// plainTextOutput only describes the successful result already in the
// Preview response. It does not run a plan or duplicate output data.
func plainTextOutput(p *al.Plan, declared al.Ports, output al.Inputs) string {
	name := ""
	for n, kind := range declared {
		if kind != al.String {
			continue
		}
		if name != "" {
			return ""
		}
		name = n
	}
	value, ok := output[name].(string)
	if name == "" || !ok || len(value) > maxPlainTextBytes ||
		!utf8.ValidString(value) || strings.ContainsRune(value, 0) || p.RequirePure() != nil {
		return ""
	}
	return name
}
