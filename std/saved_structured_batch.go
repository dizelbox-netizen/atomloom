package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const savedStructuredCap = 256 << 10

func registerSavedStructuredBatch(r *al.Registry) error {
	for _, x := range []struct {
		name, port string
		kind, out  al.Kind
		fn         func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_binary_plist_value", "bytes_base64", al.String, al.Object, savedBPDecode},
		{"file.encode_binary_plist_value", "value", al.Object, al.String, savedBPEncode},
		{"file.decode_bibtex_entries", "text", al.String, al.Records, savedBibTeX},
		{"file.decode_dxf_pairs", "text", al.String, al.Records, savedDXF},
		{"file.decode_touchstone_s2p", "text", al.String, al.Object, savedS2P},
		{"file.decode_sdp_session", "text", al.String, al.Object, savedSDP},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{x.port: x.kind}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedStructuredBytes(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedStructuredCap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedStructuredCap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedStructuredOutput(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func savedStructuredStr(s string) bool {
	return len(s) <= savedStructuredCap && utf8.ValidString(s) && !strings.ContainsRune(s, utf8.RuneError)
}
func savedStructuredText(ctx context.Context, in al.Inputs) (string, error) {
	if ctx.Err() != nil {
		return "", al.Reject(al.Canceled)
	}
	s, ok := in["text"].(string)
	if !ok || len(in) != 1 || !savedStructuredStr(s) {
		return "", al.Reject(al.Invalid)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, c := range s {
		if c < 32 && c != '\t' && c != '\n' || c == 127 {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func savedBPRead(b []byte) uint64 {
	var n uint64
	for _, c := range b {
		n = n<<8 | uint64(c)
	}
	return n
}
func savedBPWidth(n byte) bool { return n == 1 || n == 2 || n == 4 || n == 8 }

type savedBPNode struct {
	kind string
	v    any
	refs []uint64
}

func savedBPDecode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedStructuredBytes(in["bytes_base64"])
	if e != nil {
		return nil, e
	}
	if len(b) < 40 || string(b[:8]) != "bplist00" {
		return nil, bad
	}
	tr := b[len(b)-32:]
	for _, c := range tr[:6] {
		if c != 0 {
			return nil, bad
		}
	}
	ow, rw := tr[6], tr[7]
	if !savedBPWidth(ow) || !savedBPWidth(rw) {
		return nil, bad
	}
	n, top, table := savedBPRead(tr[8:16]), savedBPRead(tr[16:24]), savedBPRead(tr[24:32])
	if n == 0 || top >= n {
		return nil, bad
	}
	if n > 4096 {
		return nil, al.Reject(al.Limit)
	}
	if table < 8 || table > uint64(len(b)-32) || n*uint64(ow) != uint64(len(b)-32)-table {
		return nil, bad
	}
	offsets := make([]uint64, n)
	sorted := make([]int, n)
	for i := range offsets {
		pos := table + uint64(i)*uint64(ow)
		offsets[i] = savedBPRead(b[pos : pos+uint64(ow)])
		if offsets[i] < 8 || offsets[i] >= table {
			return nil, bad
		}
		sorted[i] = i
	}
	sort.Slice(sorted, func(i, j int) bool { return offsets[sorted[i]] < offsets[sorted[j]] })
	if offsets[sorted[0]] != 8 {
		return nil, bad
	}
	nodes := make([]savedBPNode, n)
	for j, id := range sorted {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		end := table
		if j+1 < len(sorted) {
			end = offsets[sorted[j+1]]
		}
		start := offsets[id]
		if end <= start {
			return nil, bad
		}
		raw := b[start:end]
		marker := raw[0]
		kind, low := marker>>4, marker&15
		body := raw[1:]
		switch kind {
		case 0:
			switch marker {
			case 0:
				nodes[id] = savedBPNode{kind: "null"}
			case 8:
				nodes[id] = savedBPNode{kind: "bool", v: false}
			case 9:
				nodes[id] = savedBPNode{kind: "bool", v: true}
			default:
				return nil, bad
			}
			if len(body) != 0 {
				return nil, bad
			}
		case 1:
			if low > 3 || len(body) != 1<<low {
				return nil, bad
			}
			nodes[id] = savedBPNode{kind: "int", v: int64(savedBPRead(body))}
		case 4, 5, 6, 10, 13:
			length := uint64(low)
			if low == 15 {
				if len(body) == 0 || body[0]>>4 != 1 || body[0]&15 > 3 {
					return nil, bad
				}
				w := 1 << (body[0] & 15)
				if len(body) < 1+w {
					return nil, bad
				}
				length = savedBPRead(body[1 : 1+w])
				body = body[1+w:]
			}
			if length > savedStructuredCap {
				return nil, al.Reject(al.Limit)
			}
			switch kind {
			case 4:
				if uint64(len(body)) != length {
					return nil, bad
				}
				nodes[id] = savedBPNode{kind: "data", v: base64.StdEncoding.EncodeToString(body)}
			case 5:
				if uint64(len(body)) != length {
					return nil, bad
				}
				for _, c := range body {
					if c > 127 {
						return nil, bad
					}
				}
				nodes[id] = savedBPNode{kind: "string", v: string(body)}
			case 6:
				if uint64(len(body)) != length*2 {
					return nil, bad
				}
				u := make([]uint16, length)
				for i := range u {
					u[i] = binary.BigEndian.Uint16(body[2*i : 2*i+2])
				}
				s := string(utf16.Decode(u))
				if !savedStructuredStr(s) {
					return nil, bad
				}
				nodes[id] = savedBPNode{kind: "string", v: s}
			case 10, 13:
				factor := uint64(1)
				name := "array"
				if kind == 13 {
					factor = 2
					name = "dict"
				}
				if length > 4096 || uint64(len(body)) != length*factor*uint64(rw) {
					return nil, bad
				}
				refs := make([]uint64, length*factor)
				for i := range refs {
					refs[i] = savedBPRead(body[i*int(rw) : (i+1)*int(rw)])
					if refs[i] >= n {
						return nil, bad
					}
				}
				nodes[id] = savedBPNode{kind: name, refs: refs}
			}
		default:
			return nil, bad
		}
	}
	visiting := make([]bool, n)
	used := make([]bool, n)
	expanded := 0
	budget := 0
	var expand func(uint64, int) (al.Inputs, error)
	expand = func(id uint64, depth int) (al.Inputs, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if depth > 32 || expanded >= 8192 {
			return nil, al.Reject(al.Limit)
		}
		expanded++
		budget += 64
		if budget > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		if visiting[id] {
			return nil, bad
		}
		visiting[id] = true
		used[id] = true
		defer func() { visiting[id] = false }()
		node := nodes[id]
		if s, ok := node.v.(string); ok {
			budget += len(s)
			if budget > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
		}
		switch node.kind {
		case "null", "bool", "int", "string", "data":
			return al.Inputs{"kind": node.kind, "value": node.v}, nil
		case "array":
			out := []any{}
			for _, ref := range node.refs {
				v, e := expand(ref, depth+1)
				if e != nil {
					return nil, e
				}
				out = append(out, v)
			}
			return al.Inputs{"kind": "array", "value": out}, nil
		case "dict":
			out := []any{}
			seen := map[string]bool{}
			half := len(node.refs) / 2
			for i := 0; i < half; i++ {
				key, e := expand(node.refs[i], depth+1)
				if e != nil {
					return nil, e
				}
				s, ok := key["value"].(string)
				if key["kind"] != "string" || !ok || seen[s] {
					return nil, bad
				}
				seen[s] = true
				v, e := expand(node.refs[half+i], depth+1)
				if e != nil {
					return nil, e
				}
				out = append(out, al.Inputs{"key": s, "value": v})
			}
			return al.Inputs{"kind": "dict", "value": out}, nil
		}
		return nil, bad
	}
	out, e := expand(top, 0)
	if e != nil {
		return nil, e
	}
	for _, u := range used {
		if !u {
			return nil, bad
		}
	}
	return savedStructuredOutput(ctx, out)
}
func savedBPHead(marker byte, n int) []byte {
	if n < 15 {
		return []byte{marker | byte(n)}
	}
	b := []byte{marker | 15, 0x12}
	return binary.BigEndian.AppendUint32(b, uint32(n))
}
func savedBPEncode(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	objects := [][]byte{}
	total := 8 + 32
	var add func(any, int) (uint32, error)
	add = func(raw any, depth int) (uint32, error) {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		if depth > 32 || len(objects) >= 4096 {
			return 0, al.Reject(al.Limit)
		}
		node, ok := raw.(al.Inputs)
		if !ok || len(node) != 2 {
			return 0, bad
		}
		kind, kok := node["kind"].(string)
		v, p := node["value"]
		if !kok || !p {
			return 0, bad
		}
		id := uint32(len(objects))
		objects = append(objects, nil)
		var b []byte
		switch kind {
		case "null":
			if v != nil {
				return 0, bad
			}
			b = []byte{0}
		case "bool":
			n, ok := v.(bool)
			if !ok {
				return 0, bad
			}
			b = []byte{8}
			if n {
				b[0] = 9
			}
		case "int":
			n, ok := v.(int64)
			if !ok {
				return 0, bad
			}
			b = binary.BigEndian.AppendUint64([]byte{0x13}, uint64(n))
		case "string":
			s, ok := v.(string)
			if !ok || !savedStructuredStr(s) {
				return 0, bad
			}
			ascii := true
			for _, c := range s {
				if c > 127 {
					ascii = false
					break
				}
			}
			if ascii {
				b = append(savedBPHead(0x50, len(s)), s...)
			} else {
				u := utf16.Encode([]rune(s))
				b = savedBPHead(0x60, len(u))
				for _, c := range u {
					b = binary.BigEndian.AppendUint16(b, c)
				}
			}
		case "data":
			p, e := savedStructuredBytes(v)
			if e != nil {
				return 0, e
			}
			b = append(savedBPHead(0x40, len(p)), p...)
		case "array", "dict":
			list, ok := v.([]any)
			if !ok {
				return 0, bad
			}
			if len(list) > 4096 {
				return 0, al.Reject(al.Limit)
			}
			if kind == "array" {
				b = savedBPHead(0xa0, len(list))
				for _, x := range list {
					r, e := add(x, depth+1)
					if e != nil {
						return 0, e
					}
					b = binary.BigEndian.AppendUint32(b, r)
				}
			} else {
				b = savedBPHead(0xd0, len(list))
				other := []uint32{}
				seen := map[string]bool{}
				for _, x := range list {
					entry, ok := x.(al.Inputs)
					if !ok || len(entry) != 2 {
						return 0, bad
					}
					k, kok := entry["key"].(string)
					child, p := entry["value"]
					if !kok || !p || !savedStructuredStr(k) || seen[k] {
						return 0, bad
					}
					seen[k] = true
					ki, e := add(al.Inputs{"kind": "string", "value": k}, depth+1)
					if e != nil {
						return 0, e
					}
					vi, e := add(child, depth+1)
					if e != nil {
						return 0, e
					}
					b = binary.BigEndian.AppendUint32(b, ki)
					other = append(other, vi)
				}
				for _, r := range other {
					b = binary.BigEndian.AppendUint32(b, r)
				}
			}
		default:
			return 0, bad
		}
		total += len(b) + 4
		if total > savedStructuredCap {
			return 0, al.Reject(al.Limit)
		}
		objects[id] = b
		return id, nil
	}
	top, e := add(in["value"], 0)
	if e != nil {
		return nil, e
	}
	out := []byte("bplist00")
	offsets := []uint32{}
	for _, obj := range objects {
		offsets = append(offsets, uint32(len(out)))
		out = append(out, obj...)
	}
	table := len(out)
	for _, o := range offsets {
		out = binary.BigEndian.AppendUint32(out, o)
	}
	out = append(out, 0, 0, 0, 0, 0, 0, 4, 4)
	out = binary.BigEndian.AppendUint64(out, uint64(len(objects)))
	out = binary.BigEndian.AppendUint64(out, uint64(top))
	out = binary.BigEndian.AppendUint64(out, uint64(table))
	return savedStructuredOutput(ctx, base64.StdEncoding.EncodeToString(out))
}

var savedStructIdent = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)

func savedBibTeX(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedStructuredText(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	out := []any{}
	seen := map[string]bool{}
	cells := 0
	i := 0
	skip := func() {
		for i < len(s) {
			if s[i] == ' ' || s[i] == '\t' || s[i] == '\n' {
				i++
				continue
			}
			if s[i] == '%' {
				for i < len(s) && s[i] != '\n' {
					i++
				}
				continue
			}
			break
		}
	}
	token := func() string {
		start := i
		for i < len(s) {
			c := s[i]
			if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-' || c == ':' {
				i++
			} else {
				break
			}
		}
		return s[start:i]
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		skip()
		if i == len(s) {
			break
		}
		if s[i] != '@' {
			return nil, bad
		}
		i++
		typ := strings.ToLower(token())
		if !savedStructIdent.MatchString(typ) || typ == "string" || typ == "preamble" || typ == "comment" {
			return nil, bad
		}
		skip()
		if i >= len(s) || s[i] != '{' {
			return nil, bad
		}
		i++
		skip()
		key := token()
		if key == "" || len(key) > 128 || seen[key] {
			return nil, bad
		}
		seen[key] = true
		skip()
		if i >= len(s) || s[i] != ',' {
			return nil, bad
		}
		i++
		fields := []any{}
		seenF := map[string]bool{}
		for {
			skip()
			if i >= len(s) {
				return nil, bad
			}
			if s[i] == '}' {
				i++
				break
			}
			name := strings.ToLower(token())
			if !savedStructIdent.MatchString(name) || seenF[name] {
				return nil, bad
			}
			seenF[name] = true
			skip()
			if i >= len(s) || s[i] != '=' {
				return nil, bad
			}
			i++
			skip()
			if i >= len(s) || (s[i] != '{' && s[i] != '"') {
				return nil, bad
			}
			open := s[i]
			i++
			begin := i
			depth := 1
			for i < len(s) {
				c := s[i]
				if c == '\\' {
					return nil, bad
				}
				if open == '{' {
					if c == '{' {
						depth++
						if depth > 32 {
							return nil, al.Reject(al.Limit)
						}
					} else if c == '}' {
						depth--
						if depth == 0 {
							break
						}
					}
				} else if c == '"' {
					break
				}
				i++
			}
			if i >= len(s) {
				return nil, bad
			}
			v := s[begin:i]
			i++
			fields = append(fields, al.Inputs{"name": name, "value": v})
			cells++
			if cells > 16384 {
				return nil, al.Reject(al.Limit)
			}
			skip()
			if i >= len(s) {
				return nil, bad
			}
			if s[i] == ',' {
				i++
				continue
			}
			if s[i] == '}' {
				i++
				break
			}
			return nil, bad
		}
		out = append(out, al.Inputs{"type": typ, "key": key, "fields": fields})
		if len(out) > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	if len(out) == 0 {
		return nil, bad
	}
	return savedStructuredOutput(ctx, out)
}
func savedDXF(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedStructuredText(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines)%2 != 0 || len(lines) == 0 {
		return nil, bad
	}
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	var section bool
	for i := 0; i < len(lines); i += 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw := strings.TrimSpace(lines[i])
		code, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || code < 0 || code > 1071 || strconv.FormatInt(code, 10) != raw {
			return nil, bad
		}
		v := lines[i+1]
		if code == 0 {
			switch strings.TrimSpace(v) {
			case "SECTION":
				if section {
					return nil, bad
				}
				section = true
			case "ENDSEC":
				if !section {
					return nil, bad
				}
				section = false
			case "EOF":
				if section || i+2 != len(lines) {
					return nil, bad
				}
			default:
				if !section {
					return nil, bad
				}
			}
		}
		if i == len(lines)-2 && (code != 0 || strings.TrimSpace(v) != "EOF") {
			return nil, bad
		}
		out = append(out, al.Inputs{"code": code, "value": v})
	}
	return savedStructuredOutput(ctx, out)
}

var savedS2PDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func savedS2P(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedStructuredText(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	lines := strings.Split(s, "\n")
	if len(lines) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	unit, format, reference := "", "", ""
	rows := []any{}
	pending := []string{}
	dec := func(v string) bool { return len(v) <= 128 && savedS2PDecimal.MatchString(v) }
	for _, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, _, _ = strings.Cut(l, "!")
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if f[0] == "#" {
			if unit != "" || len(f) != 6 || !strings.EqualFold(f[2], "S") || !strings.EqualFold(f[4], "R") || !dec(f[5]) {
				return nil, bad
			}
			unit = strings.ToUpper(f[1])
			format = strings.ToUpper(f[3])
			reference = f[5]
			if (unit != "HZ" && unit != "KHZ" && unit != "MHZ" && unit != "GHZ") || (format != "RI" && format != "MA" && format != "DB") {
				return nil, bad
			}
			continue
		}
		if unit == "" {
			return nil, bad
		}
		for _, v := range f {
			if !dec(v) {
				return nil, bad
			}
			pending = append(pending, v)
			if len(pending) == 9 {
				rows = append(rows, al.Inputs{"frequency": pending[0], "s11": []any{pending[1], pending[2]}, "s21": []any{pending[3], pending[4]}, "s12": []any{pending[5], pending[6]}, "s22": []any{pending[7], pending[8]}})
				pending = nil
				if len(rows) > 4096 {
					return nil, al.Reject(al.Limit)
				}
			}
		}
	}
	if unit == "" || len(pending) != 0 || len(rows) == 0 {
		return nil, bad
	}
	return savedStructuredOutput(ctx, al.Inputs{"unit": unit, "parameter": "S", "format": format, "reference_ohms": reference, "rows": rows})
}
func savedSDP(ctx context.Context, in al.Inputs) (any, error) {
	s, e := savedStructuredText(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	session := []any{}
	media := []any{}
	var current al.Inputs
	seen := map[byte]bool{}
	for i, l := range lines {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(l) < 2 || l[1] != '=' || !strings.ContainsRune("vosiuepcbtrzkam", rune(l[0])) {
			return nil, bad
		}
		field, v := l[:1], l[2:]
		if i == 0 && l != "v=0" {
			return nil, bad
		}
		if field == "m" {
			if !seen['v'] || !seen['o'] || !seen['s'] || !seen['t'] || len(strings.Fields(v)) < 4 {
				return nil, bad
			}
			current = al.Inputs{"description": v, "fields": []any{}}
			media = append(media, current)
			if len(media) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			continue
		}
		row := al.Inputs{"field": field, "value": v}
		if current == nil {
			if strings.ContainsRune("vos", rune(l[0])) && seen[l[0]] {
				return nil, bad
			}
			seen[l[0]] = true
			session = append(session, row)
		} else {
			if strings.ContainsRune("vosutr", rune(l[0])) {
				return nil, bad
			}
			current["fields"] = append(current["fields"].([]any), row)
		}
	}
	if !seen['v'] || !seen['o'] || !seen['s'] || !seen['t'] {
		return nil, bad
	}
	return savedStructuredOutput(ctx, al.Inputs{"session": session, "media": media})
}
