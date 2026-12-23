package std

import (
	"encoding/json"
	"encoding/xml"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	wordMLTableLimit      = 64
	wordMLTableColumns    = 64
	wordMLTableCells      = 2048
	wordMLTableCellBytes  = 16 << 10
	wordMLTableOutputSize = 512 << 10
)

const (
	wordMLXMLURI   = "http://www.w3.org/XML/1998/namespace"
	wordMLXMLNSURI = "http://www.w3.org/2000/xmlns/"
)

// Called only for namespace declaration attributes in the table-mode XML
// 1.0 profile. encoding/xml leaves declarations visible in this form.
func validWordMLTableNamespaceDecl(a xml.Attr) bool {
	// encoding/xml uses the literal Space "xmlns" as its declaration
	// marker. A regular prefix bound to that literal URI would make a
	// foreign attribute indistinguishable from a declaration after token
	// resolution. Refuse this ambiguous binding in the new profile.
	if a.Value == wordMLXMLNSURI || a.Value == "xmlns" {
		return false
	}
	if a.Name.Space == "xmlns" {
		switch a.Name.Local {
		case "", "xmlns":
			return false
		case "xml":
			return a.Value == wordMLXMLURI
		default:
			return a.Value != "" && a.Value != wordMLXMLURI
		}
	}
	// The default namespace may be cleared, but never set to the reserved
	// XML or XMLNS namespace. Element names themselves remain checked.
	return a.Name.Space == "" && a.Name.Local == "xmlns" && a.Value != wordMLXMLURI
}

type wordMLTableState struct {
	tables      int
	rows        int
	rowCells    int
	width       int
	gridCols    int
	paragraphs  []string
	cellBytes   int
	outputBytes int
	cells       []any
}

func newWordMLTableState() *wordMLTableState {
	// Include the JSON array delimiters; account for commas per cell below.
	return &wordMLTableState{outputBytes: 2, cells: []any{}}
}

func wordMLTableWidth(attrs map[xml.Name]string, key string, allowZero bool) bool {
	s, ok := attrs[xml.Name{Space: wordMLNS, Local: key}]
	if !ok {
		return false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	return err == nil && strconv.FormatUint(n, 10) == s && (allowZero || n > 0)
}

func wordMLTableWidthMetadata(attrs map[xml.Name]string) bool {
	if len(attrs) != 2 {
		return false
	}
	typ := attrs[xml.Name{Space: wordMLNS, Local: "type"}]
	switch typ {
	case "dxa":
		return wordMLTableWidth(attrs, "w", false)
	case "auto":
		return attrs[xml.Name{Space: wordMLNS, Local: "w"}] == "0"
	default:
		return false
	}
}

// Handled names are limited to the explicit grammar. Metadata elements with
// attributes are text-free leaves; containers permit XML inter-element
// whitespace, but no hidden non-whitespace content or unknown children.
func (s *wordMLTableState) start(name, parent string, attrs map[xml.Name]string, history map[string]bool, finalSection bool) (bool, bool, error) {
	invalid := func() (bool, bool, error) { return true, false, al.Reject(al.Invalid) }
	limit := func() (bool, bool, error) { return true, false, al.Reject(al.Limit) }
	switch {
	case parent == "body" && name == "tbl":
		if finalSection || len(attrs) != 0 {
			return invalid()
		}
		if s.tables >= wordMLTableLimit {
			return limit()
		}
		s.tables++
		s.rows = 0
		s.rowCells = 0
		s.width = 0
		s.gridCols = 0
	case parent == "tbl" && name == "tblPr":
		if len(attrs) != 0 || history[name] || history["tblGrid"] || history["tr"] {
			return invalid()
		}
	case parent == "tblPr" && name == "tblW":
		if history[name] || !wordMLTableWidthMetadata(attrs) {
			return invalid()
		}
		return true, true, nil
	case parent == "tbl" && name == "tblGrid":
		if len(attrs) != 0 || history[name] || history["tr"] {
			return invalid()
		}
	case parent == "tblGrid" && name == "gridCol":
		if len(attrs) != 1 || !wordMLTableWidth(attrs, "w", false) {
			return invalid()
		}
		if s.gridCols >= wordMLTableColumns {
			return limit()
		}
		s.gridCols++
		return true, true, nil
	case parent == "tbl" && name == "tr":
		if len(attrs) != 0 {
			return invalid()
		}
		s.rowCells = 0
	case parent == "tr" && name == "trPr":
		if len(attrs) != 0 || history[name] || history["tc"] {
			return invalid()
		}
	case parent == "tr" && name == "tc":
		if len(attrs) != 0 {
			return invalid()
		}
		if s.rowCells >= wordMLTableColumns || len(s.cells) >= wordMLTableCells {
			return limit()
		}
		s.paragraphs = []string{}
		s.cellBytes = 0
	case parent == "tc" && name == "tcPr":
		if len(attrs) != 0 || history[name] || history["p"] {
			return invalid()
		}
	case parent == "tcPr" && name == "tcW":
		if history[name] || !wordMLTableWidthMetadata(attrs) {
			return invalid()
		}
		return true, true, nil
	default:
		return false, false, nil
	}
	return true, false, nil
}

func (s *wordMLTableState) addParagraph(text string) error {
	cost := len(text)
	if len(s.paragraphs) > 0 {
		cost++
	}
	if cost > wordMLTableCellBytes-s.cellBytes {
		return al.Reject(al.Limit)
	}
	s.cellBytes += cost
	s.paragraphs = append(s.paragraphs, text)
	return nil
}

func (s *wordMLTableState) end(name string) error {
	switch name {
	case "tblGrid":
		if s.gridCols == 0 {
			return al.Reject(al.Invalid)
		}
		s.width = s.gridCols
	case "tc":
		if len(s.paragraphs) == 0 {
			return al.Reject(al.Invalid)
		}
		paragraphs := make([]any, len(s.paragraphs))
		for i, p := range s.paragraphs {
			paragraphs[i] = p
		}
		t, r, c := s.tables-1, s.rows, s.rowCells
		row := al.Inputs{"id": strconv.Itoa(t) + ":" + strconv.Itoa(r) + ":" + strconv.Itoa(c),
			"table": int64(t), "row": int64(r), "column": int64(c),
			"paragraphs": paragraphs, "text": strings.Join(s.paragraphs, "\n")}
		raw, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Failed)
		}
		cost := len(raw)
		if len(s.cells) > 0 {
			cost++
		}
		if cost > wordMLTableOutputSize-s.outputBytes {
			return al.Reject(al.Limit)
		}
		s.outputBytes += cost
		s.cells = append(s.cells, row)
		s.rowCells++
	case "tr":
		if s.rowCells == 0 {
			return al.Reject(al.Invalid)
		}
		if s.width == 0 {
			s.width = s.rowCells
		}
		if s.rowCells != s.width {
			return al.Reject(al.Invalid)
		}
		s.rows++
	case "tbl":
		if s.rows == 0 {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}
