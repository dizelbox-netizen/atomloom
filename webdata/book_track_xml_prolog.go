package webdata

import (
	"regexp"
	"strings"
)

var xml10UTF8Declaration = regexp.MustCompile(`^<\?xml[ \t\r\n]+version[ \t\r\n]*=[ \t\r\n]*("1\.0"|'1\.0')([ \t\r\n]+encoding[ \t\r\n]*=[ \t\r\n]*("(?i:utf-8)"|'(?i:utf-8)'))?([ \t\r\n]+standalone[ \t\r\n]*=[ \t\r\n]*("(yes|no)"|'(yes|no)'))?[ \t\r\n]*\?>`)

// parseXML10UTF8 adds XML 1.0 declaration syntax validation for the narrow
// EPUB and GPX profiles. RawToken alone accepts arbitrary xml pseudo-attributes.
// Leave shared feed/worksheet/XML behavior and all original input bytes intact.
func parseXML10UTF8(source string) (*xn, error) {
	initial := strings.TrimPrefix(source, "\ufeff")
	if strings.HasPrefix(initial, "<?xml") && !xml10UTF8Declaration.MatchString(initial) {
		return nil, xmlBad()
	}
	return parseBoundedXML(source, false)
}
