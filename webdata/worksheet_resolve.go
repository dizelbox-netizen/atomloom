package webdata

import (
	"context"
	"encoding/xml"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	workbookResolverBytes     = 128 << 10
	workbookSheetLimit        = 128
	workbookRelationshipLimit = 256
	officeRelationshipNS      = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRelationshipNS     = "http://schemas.openxmlformats.org/package/2006/relationships"
	calcExtensionNS           = "http://schemas.libreoffice.org/"
	calcExtensionURI          = "{7626C862-2A13-11E5-B345-FEFF819CDC9F}"
)

func registerWorksheetResolve(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "worksheet.resolve_member", Version: "1.0.0", Inputs: al.Ports{"workbook": al.String, "relationships": al.String, "sheet": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, i al.Inputs) (any, error) {
			return resolveWorksheetMember(i["workbook"].(string), i["relationships"].(string), i["sheet"].(string))
		},
	})
}

func parseWorkbookPart(s string) (*xn, error) {
	if len(s) > workbookResolverBytes {
		return nil, xmlLimit()
	}
	return parseStrictOfficePart(s)
}

func parseStrictOfficePart(s string) (*xn, error) {
	s = strings.TrimPrefix(s, "\ufeff")
	for _, prefix := range []string{`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`, `<?xml version="1.0" encoding="UTF-8"?>`} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	return parseBoundedXML(s, true)
}

func workbookName(n *xn, ns, name string) bool { return n.name == (xml.Name{Space: ns, Local: name}) }

func workbookAttrs(n *xn, names string) bool {
	for _, a := range n.a {
		if a.Name.Space != "" || !strings.Contains(" "+names+" ", " "+a.Name.Local+" ") || len(a.Value) > 256 {
			return false
		}
	}
	return true
}

func workbookLeaf(n *xn, names string) bool {
	return len(n.kids) == 0 && worksheetWhitespace(n) && workbookAttrs(n, names)
}

func workbookInert(n *xn) bool {
	switch n.name.Local {
	case "fileVersion":
		return workbookLeaf(n, "appName lowestEdited")
	case "workbookPr":
		return workbookLeaf(n, "backupFile showObjects date1904")
	case "workbookProtection":
		return workbookLeaf(n, "")
	case "calcPr":
		return workbookLeaf(n, "iterateCount refMode iterate iterateDelta")
	case "bookViews":
		return len(n.a) == 0 && len(n.kids) == 1 && worksheetWhitespace(n) && worksheetName(n.kids[0], "workbookView") && workbookLeaf(n.kids[0], "showHorizontalScroll showVerticalScroll showSheetTabs xWindow yWindow windowWidth windowHeight tabRatio firstSheet activeTab")
	case "extLst":
		if len(n.a) != 0 || len(n.kids) != 1 || !worksheetWhitespace(n) {
			return false
		}
		a := n.kids[0]
		if !worksheetName(a, "ext") || len(a.a) != 1 || a.a[0].Name != (xml.Name{Local: "uri"}) || a.a[0].Value != calcExtensionURI || len(a.kids) != 1 || !worksheetWhitespace(a) {
			return false
		}
		b := a.kids[0]
		return workbookName(b, calcExtensionNS, "extCalcPr") && len(b.a) == 1 && workbookLeaf(b, "stringRefSyntax") && b.a[0].Value == "CalcA1ExcelA1"
	}
	return false
}

func workbookLabel(s string) bool {
	return s != "" && len(s) <= 256 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func workbookPortableID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for j := 0; j < len(s); j++ {
		c := s[j]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || j > 0 && (c == '_' || c == '-') {
			continue
		}
		return false
	}
	return true
}
func workbookPortableStem(s string) bool {
	if !workbookPortableID(s) {
		return false
	}
	s = strings.ToLower(s)
	switch s {
	case "con", "prn", "aux", "nul":
		return false
	}
	return len(s) != 4 || !(strings.HasPrefix(s, "com") || strings.HasPrefix(s, "lpt")) || s[3] < '1' || s[3] > '9'
}

func workbookSheetID(s string) bool {
	if len(s) == 0 || len(s) > 10 || s[0] == '0' {
		return false
	}
	var id uint64
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
		id = id*10 + uint64(c-'0')
	}
	return id > 0 && id <= 4294967295
}

func workbookSheets(root *xn) (map[string]string, error) {
	if !worksheetName(root, "workbook") || len(root.a) != 0 || !worksheetWhitespace(root) {
		return nil, xmlBad()
	}
	var sheets *xn
	metadata := map[string]bool{}
	for _, n := range root.kids {
		if n.name.Space != worksheetNS || metadata[n.name.Local] {
			return nil, xmlBad()
		}
		metadata[n.name.Local] = true
		if n.name.Local == "sheets" {
			sheets = n
		} else if !workbookInert(n) {
			return nil, xmlBad()
		}
	}
	if sheets == nil || len(sheets.a) != 0 || !worksheetWhitespace(sheets) || len(sheets.kids) == 0 {
		return nil, xmlBad()
	}
	if len(sheets.kids) > workbookSheetLimit {
		return nil, xmlLimit()
	}
	table := make(map[string]string, len(sheets.kids))
	sheetIDs, relIDs := map[string]bool{}, map[string]bool{}
	var names []string
	for _, n := range sheets.kids {
		if !worksheetName(n, "sheet") || len(n.kids) != 0 || !worksheetWhitespace(n) {
			return nil, xmlBad()
		}
		name, id, relationship, mode := "", "", "", "visible"
		for _, a := range n.a {
			switch a.Name {
			case xml.Name{Local: "name"}:
				name = a.Value
			case xml.Name{Local: "sheetId"}:
				id = a.Value
			case xml.Name{Space: officeRelationshipNS, Local: "id"}:
				relationship = a.Value
			case xml.Name{Local: "state"}:
				mode = a.Value
			default:
				return nil, xmlBad()
			}
		}
		if !workbookLabel(name) || !workbookSheetID(id) || !workbookPortableID(relationship) || mode != "visible" && mode != "hidden" && mode != "veryHidden" {
			return nil, xmlBad()
		}
		if sheetIDs[id] || relIDs[relationship] {
			return nil, al.Reject(al.Conflict)
		}
		for _, prior := range names {
			if strings.EqualFold(prior, name) {
				return nil, al.Reject(al.Conflict)
			}
		}
		names = append(names, name)
		sheetIDs[id], relIDs[relationship] = true, true
		table[name] = relationship
	}
	return table, nil
}

func workbookRelationships(root *xn) (map[string]string, error) {
	if !workbookName(root, packageRelationshipNS, "Relationships") || len(root.a) != 0 || !worksheetWhitespace(root) {
		return nil, xmlBad()
	}
	if len(root.kids) > workbookRelationshipLimit {
		return nil, xmlLimit()
	}
	worksheets := make(map[string]string)
	ids, targets := map[string]bool{}, map[string]bool{}
	for _, n := range root.kids {
		if !workbookName(n, packageRelationshipNS, "Relationship") || !workbookLeaf(n, "Id Type Target TargetMode") {
			return nil, xmlBad()
		}
		id, typ, target, mode := "", "", "", "Internal"
		for _, a := range n.a {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Type":
				typ = a.Value
			case "Target":
				target = a.Value
			case "TargetMode":
				mode = a.Value
			}
		}
		if !workbookPortableID(id) || mode != "Internal" {
			return nil, xmlBad()
		}
		if ids[id] {
			return nil, al.Reject(al.Conflict)
		}
		ids[id] = true
		switch typ {
		case officeRelationshipNS + "/worksheet":
			stem, pre := strings.CutPrefix(target, "worksheets/")
			stem, suf := strings.CutSuffix(stem, ".xml")
			if !pre || !suf || !workbookPortableStem(stem) {
				return nil, xmlBad()
			}
			worksheets[id] = "xl/" + target
		case officeRelationshipNS + "/styles":
			if target != "styles.xml" {
				return nil, xmlBad()
			}
		case officeRelationshipNS + "/sharedStrings":
			if target != "sharedStrings.xml" {
				return nil, xmlBad()
			}
		case officeRelationshipNS + "/theme":
			stem, pre := strings.CutPrefix(target, "theme/")
			stem, suf := strings.CutSuffix(stem, ".xml")
			if !pre || !suf || !workbookPortableStem(stem) {
				return nil, xmlBad()
			}
		default:
			return nil, xmlBad()
		}
		canonical := strings.ToLower(target)
		if targets[canonical] {
			return nil, al.Reject(al.Conflict)
		}
		targets[canonical] = true
	}
	return worksheets, nil
}

func resolveWorksheetMember(workbook, relationships, sheet string) (any, error) {
	if len(sheet) > 256 || len(workbook) > workbookResolverBytes || len(relationships) > workbookResolverBytes {
		return nil, xmlLimit()
	}
	if !workbookLabel(sheet) {
		return nil, xmlBad()
	}
	book, e := parseWorkbookPart(workbook)
	if e != nil {
		return nil, e
	}
	sheets, e := workbookSheets(book)
	if e != nil {
		return nil, e
	}
	rel, e := parseWorkbookPart(relationships)
	if e != nil {
		return nil, e
	}
	members, e := workbookRelationships(rel)
	if e != nil {
		return nil, e
	}
	for _, id := range sheets {
		if members[id] == "" {
			return nil, xmlBad()
		}
	}
	member, ok := sheets[sheet]
	if !ok {
		return nil, xmlBad()
	}
	return members[member], nil
}
