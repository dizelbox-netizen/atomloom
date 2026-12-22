package webdata

import al "github.com/dizelbox-netizen/atomloom"

// ValidateHTMLCardLayout checks the exact selector and field grammar used by
// html.card_fields without accepting, reading, or parsing any HTML.
func ValidateHTMLCardLayout(cardSelector string, fields []any) error {
	if len(fields) > htmlCardMaxFields {
		return al.Reject(al.Limit)
	}
	for _, field := range fields {
		if _, ok := field.(al.Inputs); !ok {
			return al.Reject(al.Invalid)
		}
	}
	if _, err := parseHTMLSelector(cardSelector); err != nil {
		return err
	}
	_, err := parseHTMLCardFields(fields)
	return err
}
