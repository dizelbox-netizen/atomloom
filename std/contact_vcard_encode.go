package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func writeFoldedVCard(out *strings.Builder, line string) error {
	if len(line) > vcardMaxLine {
		return al.Reject(al.Limit)
	}
	width := 75
	for len(line) > 0 {
		n := min(width, len(line))
		for n < len(line) && !utf8.RuneStart(line[n]) {
			n--
		}
		need := n + 2
		if width == 74 {
			need++
		}
		if need > vcardMaxInput-out.Len() {
			return al.Reject(al.Limit)
		}
		if width == 74 {
			out.WriteByte(' ')
		}
		out.WriteString(line[:n])
		out.WriteString("\r\n")
		width = 74
		line = line[n:]
	}
	return nil
}

func vcardEncodeName(raw any) (string, error) {
	n, ok := raw.(al.Inputs)
	if !ok || len(n) != 5 {
		return "", al.Reject(al.Invalid)
	}
	var out strings.Builder
	for i, key := range []string{"family", "given", "additional", "prefix", "suffix"} {
		text, ok := n[key].(string)
		if !ok {
			return "", al.Reject(al.Invalid)
		}
		escaped, e := icsEscapeLiteral(text)
		if e != nil {
			return "", e
		}
		size := len(escaped) + out.Len() + 2
		if i > 0 {
			size++
		}
		if size > vcardMaxLine {
			return "", al.Reject(al.Limit)
		}
		if i > 0 {
			out.WriteByte(';')
		}
		out.WriteString(escaped)
	}
	return "N:" + out.String(), nil
}

func vcardEncodeDetail(prop string, raw any) (string, error) {
	row, ok := raw.(al.Inputs)
	if !ok {
		return "", al.Reject(al.Invalid)
	}
	value, a := row["value"].(string)
	types, b := row["types"].([]any)
	if !a || !b || len(types) > 5 {
		return "", al.Reject(al.Invalid)
	}
	if len(value) > vcardMaxLine {
		return "", al.Reject(al.Limit)
	}
	header, kind := prop, "text"
	if prop == "TEL" {
		var valid bool
		kind, valid = row["kind"].(string)
		if len(row) != 3 || !valid {
			return "", al.Reject(al.Invalid)
		}
		switch kind {
		case "text":
			header += ";VALUE=text"
		case "tel_uri":
			header += ";VALUE=uri"
		default:
			return "", al.Reject(al.Invalid)
		}
	} else if len(row) != 2 {
		return "", al.Reject(al.Invalid)
	}
	if len(types) > 0 {
		names := make([]string, 0, len(types))
		for _, v := range types {
			s, ok := v.(string)
			if !ok || !(s == "home" || s == "work" || prop == "TEL" && (s == "cell" || s == "voice" || s == "fax")) {
				return "", al.Reject(al.Invalid)
			}
			names = append(names, s)
		}
		header += ";TYPE=" + strings.Join(names, ",")
	}
	wire := value
	if kind == "text" {
		var e error
		wire, e = icsEscapeLiteral(value)
		if e != nil {
			return "", e
		}
	}
	// Reuse exactly the decoder's profile checks (including unique tags).
	if _, e := vcardDetail(prop, header, wire); e != nil {
		return "", e
	}
	return header + ":" + wire, nil
}

func encodeVCard(in al.Inputs) (any, error) {
	rows := in["contacts"].([]any)
	if len(rows) > vcardMaxCards {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(rows))
	var output strings.Builder
	decodedBytes := 2
	for i, value := range rows {
		row := value.(al.Inputs)
		uid, a := row["uid"].(string)
		fn, b := row["formatted_name"].(string)
		name, c := row["name"]
		emails, d := row["emails"].([]any)
		phones, e := row["phones"].([]any)
		if len(row) != 5 || !a || !b || !c || !d || !e || strings.TrimSpace(uid) == "" || strings.TrimSpace(fn) == "" {
			return bad()
		}
		if len(uid) > 256 || len(emails) > vcardMaxDetail || len(phones) > vcardMaxDetail {
			return nil, al.Reject(al.Limit)
		}
		if seen[uid] {
			return nil, al.Reject(al.Conflict)
		}
		seen[uid] = true

		wireUID, property := uid, "UID"
		if !vcardUUID(uid) {
			var e error
			wireUID, e = icsEscapeLiteral(uid)
			if e != nil {
				return nil, e
			}
			if strings.ContainsAny(uid, "\t\n") {
				return bad()
			}
			property = "UID;VALUE=text"
		}
		escaped, e2 := icsEscapeLiteral(fn)
		if e2 != nil {
			return nil, e2
		}
		for _, line := range []string{"BEGIN:VCARD", "VERSION:4.0", property + ":" + wireUID, "FN:" + escaped} {
			if e := writeFoldedVCard(&output, line); e != nil {
				return nil, e
			}
		}
		if name != nil {
			line, e := vcardEncodeName(name)
			if e != nil {
				return nil, e
			}
			if e = writeFoldedVCard(&output, line); e != nil {
				return nil, e
			}
		}
		for _, details := range []struct {
			prop   string
			values []any
		}{{"EMAIL", emails}, {"TEL", phones}} {
			for _, item := range details.values {
				line, e := vcardEncodeDetail(details.prop, item)
				if e != nil {
					return nil, e
				}
				if e = writeFoldedVCard(&output, line); e != nil {
					return nil, e
				}
			}
		}
		if e := writeFoldedVCard(&output, "END:VCARD"); e != nil {
			return nil, e
		}
		serialized, e3 := json.Marshal(row)
		if e3 != nil {
			return bad()
		}
		decodedBytes += len(serialized)
		if i > 0 {
			decodedBytes++
		}
		if decodedBytes > vcardMaxOutput {
			return nil, al.Reject(al.Limit)
		}
	}
	return output.String(), nil
}
