package std

import al "github.com/dizelbox-netizen/atomloom"

// The public dialect names select only the separator. Double quotes, row
// widths, headers, cell types and output limits retain the strict CSV rules.
func dsvDelimiter(name string) (rune, error) {
	switch name {
	case "tab":
		return '\t', nil
	case "semicolon":
		return ';', nil
	case "comma":
		return ',', nil
	default:
		return 0, al.Reject(al.Invalid)
	}
}

func dsvSchemaDecode(in al.Inputs) (any, error) {
	delimiter, err := dsvDelimiter(in["delimiter"].(string))
	if err != nil {
		return nil, err
	}
	return delimitedSchemaDecode(in, delimiter)
}

func dsvSchemaExport(in al.Inputs) (any, error) {
	delimiter, err := dsvDelimiter(in["delimiter"].(string))
	if err != nil {
		return nil, err
	}
	return delimitedSchemaExport(in, delimiter)
}
