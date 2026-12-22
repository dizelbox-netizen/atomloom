package std

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"hash/crc32"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	docxTextMaxParagraphs     = 2048
	docxTextMaxParagraphBytes = 16 << 10
	docxTextMaxXML            = 256 << 10
	docxTextMaxTokens         = 32768
	docxTextMaxArchive        = 512 << 10
	docxTextRelNS             = "http://schemas.openxmlformats.org/package/2006/relationships"
	docxTextOfficeRel         = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

func registerWordMLTextDOCX(r *al.Registry) error {
	return add(r, "wordml.encode_docx_text", al.Ports{"paragraphs": al.Array}, al.String, encodeWordMLTextDOCX)
}

func validDOCXReportText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || r >= 0xfdd0 && r <= 0xfdef || r&0xfffe == 0xfffe {
			return false
		}
	}
	return true
}

func encodeWordMLTextDOCX(in al.Inputs) (any, error) {
	paragraphs := in["paragraphs"].([]any)
	if len(paragraphs) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(paragraphs) > docxTextMaxParagraphs {
		return nil, al.Reject(al.Limit)
	}
	var sourceBytes int
	for _, raw := range paragraphs {
		p, ok := raw.(string)
		if !ok || !validDOCXReportText(p) {
			return nil, al.Reject(al.Invalid)
		}
		sourceBytes += len(p)
		if len(p) > docxTextMaxParagraphBytes || sourceBytes > docxTextMaxXML {
			return nil, al.Reject(al.Limit)
		}
	}
	const head = `<w:document xmlns:w="` + wordMLNS + `"><w:body>`
	const tail = `</w:body></w:document>`
	var document bytes.Buffer
	document.WriteString(xml.Header)
	document.WriteString(head)
	// XML declaration, line break, document/body opening and closing.
	tokens := 6
	room := func() bool { return document.Len()+len(tail) <= docxTextMaxXML && tokens <= docxTextMaxTokens }
	for _, raw := range paragraphs {
		p := raw.(string)
		if p == "" {
			document.WriteString("<w:p/>")
			tokens += 2
			if !room() {
				return nil, al.Reject(al.Limit)
			}
			continue
		}
		document.WriteString("<w:p><w:r>")
		tokens += 4
		for p != "" {
			next := strings.IndexAny(p, "\t\n")
			if next < 0 {
				next = len(p)
			}
			if next > 0 {
				document.WriteString(`<w:t xml:space="preserve">`)
				if e := xml.EscapeText(&document, []byte(p[:next])); e != nil {
					return nil, al.Reject(al.Failed)
				}
				document.WriteString("</w:t>")
				tokens += 3
			}
			if next == len(p) {
				break
			}
			if p[next] == '\t' {
				document.WriteString("<w:tab/>")
			} else {
				document.WriteString("<w:br/>")
			}
			tokens += 2
			p = p[next+1:]
			if !room() {
				return nil, al.Reject(al.Limit)
			}
		}
		document.WriteString("</w:r></w:p>")
		if !room() {
			return nil, al.Reject(al.Limit)
		}
	}
	document.WriteString(tail)
	var output bytes.Buffer
	w := zip.NewWriter(&output)
	members := []struct{ name, text string }{
		{"[Content_Types].xml", xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", xml.Header + `<Relationships xmlns="` + docxTextRelNS + `"><Relationship Id="rId1" Type="` + docxTextOfficeRel + `/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", document.String()},
	}
	for _, m := range members {
		data := []byte(m.text)
		// With fixed known sizes and CRC, put real sizes in the local
		// header rather than using a Store-plus-data-descriptor stream.
		f, e := w.CreateRaw(&zip.FileHeader{Name: m.name, Method: zip.Store, ReaderVersion: 20, CreatorVersion: 20,
			ModifiedDate: 33, // 1980-01-01, first representable DOS date.
			CRC32:        crc32.ChecksumIEEE(data), CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data))})
		if e != nil {
			return nil, al.Reject(al.Failed)
		}
		if _, e = f.Write(data); e != nil {
			return nil, al.Reject(al.Failed)
		}
	}
	if e := w.Close(); e != nil {
		return nil, al.Reject(al.Failed)
	}
	if output.Len() > docxTextMaxArchive {
		return nil, al.Reject(al.Limit)
	}
	return base64.StdEncoding.EncodeToString(output.Bytes()), nil
}
