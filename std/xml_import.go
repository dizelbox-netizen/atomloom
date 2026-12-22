package std

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerXMLImport(r *al.Registry) error {
	return add(r, "xml.import_records", al.Ports{"text": al.String, "root": al.String, "row": al.String, "columns": al.Array, "schema": al.Object},
		al.Records, importXMLRecords)
}

func xmlImportToken(d *xml.Decoder) (xml.Token, error) {
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		switch t := token.(type) {
		case xml.CharData:
			if strings.Trim(string(t), " \r\n\t") != "" {
				return nil, al.Reject(al.Invalid)
			}
		case xml.StartElement, xml.EndElement:
			return token, nil
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
}

func xmlImportStart(t xml.Token, name string) bool {
	el, ok := t.(xml.StartElement)
	return ok && el.Name.Local == name && el.Name.Space == "" && len(el.Attr) == 0
}

func xmlImportEnd(t xml.Token, name string) bool {
	el, ok := t.(xml.EndElement)
	return ok && el.Name.Local == name && el.Name.Space == ""
}

func xmlImportField(d *xml.Decoder, name string, kind al.Kind) (any, error) {
	start, err := xmlImportToken(d)
	if err != nil || !xmlImportStart(start, name) {
		return bad()
	}
	var text strings.Builder
	for {
		token, err := d.Token()
		if err != nil {
			return bad()
		}
		if xmlImportEnd(token, name) {
			break
		}
		value, ok := token.(xml.CharData)
		if !ok {
			return bad()
		}
		if text.Len()+len(value) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		text.Write(value)
	}
	s := text.String()
	switch kind {
	case al.String:
		return s, nil
	case al.Int:
		n, e := strconv.ParseInt(s, 10, 64)
		if e == nil && strconv.FormatInt(n, 10) == s {
			return n, nil
		}
	case al.Bool:
		if s == "true" || s == "false" {
			return s == "true", nil
		}
	}
	return bad()
}

func importXMLRecords(in al.Inputs) (any, error) {
	source, root, row := in["text"].(string), in["root"].(string), in["row"].(string)
	columns, schema := in["columns"].([]any), in["schema"].(al.Inputs)
	if len(source) > xmlExportBytes || len(columns) > 32 || len(schema) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || len(columns) == 0 || len(columns) != len(schema) {
		return bad()
	}
	if e := xmlExportName(root); e != nil {
		return nil, e
	}
	if e := xmlExportName(row); e != nil {
		return nil, e
	}
	names, kinds, seen := make([]string, 0, len(columns)), make([]al.Kind, 0, len(columns)), map[string]bool{}
	for _, c := range columns {
		name, ok := c.(string)
		if !ok || seen[name] {
			return bad()
		}
		if e := xmlExportName(name); e != nil {
			return nil, e
		}
		kind, _ := schema[name].(string)
		switch al.Kind(kind) {
		case al.String, al.Int, al.Bool:
		default:
			return bad()
		}
		names, kinds, seen[name] = append(names, name), append(kinds, al.Kind(kind)), true
	}
	d := xml.NewDecoder(strings.NewReader(source))
	token, err := xmlImportToken(d)
	if err != nil || !xmlImportStart(token, root) {
		return bad()
	}
	result, size := []any{}, 2
	for {
		token, err = xmlImportToken(d)
		if err != nil {
			return bad()
		}
		if xmlImportEnd(token, root) {
			break
		}
		if !xmlImportStart(token, row) {
			return bad()
		}
		if len(result) == 1024 || (len(result)+1)*len(names) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		record := make(al.Inputs, len(names))
		for i, name := range names {
			value, err := xmlImportField(d, name, kinds[i])
			if err != nil {
				return nil, err
			}
			record[name] = value
		}
		end, err := xmlImportToken(d)
		if err != nil || !xmlImportEnd(end, row) {
			return bad()
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return bad()
		}
		size += len(raw)
		if len(result) > 0 {
			size++
		}
		if size > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		result = append(result, record)
	}
	if _, err := xmlImportToken(d); !errors.Is(err, io.EOF) {
		return bad()
	}
	return result, nil
}
