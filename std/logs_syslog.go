package std

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	syslogMaxSource = 256 << 10
	syslogMaxLine   = 4 << 10
	syslogMaxRows   = 2048
	syslogMaxOutput = 1 << 20
)

func registerSyslog(r *al.Registry) error {
	return add(r, "logs.decode_syslog", al.Ports{"text": al.String}, al.Records, decodeSyslog)
}

func decodeSyslog(in al.Inputs) (any, error) {
	source := in["text"].(string)
	if len(source) > syslogMaxSource {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(source) || strings.HasSuffix(source, "\r") {
		return bad()
	}
	out := make([]any, 0)
	if source == "" {
		return out, nil
	}
	source = strings.TrimSuffix(source, "\n")
	size := 2
	for text := range strings.SplitSeq(source, "\n") {
		line := strings.TrimSuffix(text, "\r")
		if len(line) > syslogMaxLine || len(out) >= syslogMaxRows {
			return nil, al.Reject(al.Limit)
		}
		row, e := decodeSyslogLine(line)
		if e != nil {
			return nil, e
		}
		wire, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > syslogMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

func decodeSyslogLine(line string) (al.Inputs, error) {
	var header [6]string
	rest := line
	for i := range header {
		v, next, ok := strings.Cut(rest, " ")
		if !ok || v == "" {
			return nil, al.Reject(al.Invalid)
		}
		header[i], rest = v, next
	}
	priority, ok := parseSyslogPriority(header[0])
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	stamp := header[1]
	if len(stamp) != 20 || stamp[19] != 'Z' || stamp[:4] == "0000" {
		return nil, al.Reject(al.Invalid)
	}
	t, e := time.Parse(time.RFC3339, stamp)
	if e != nil || t.Format(time.RFC3339) != stamp {
		return nil, al.Reject(al.Invalid)
	}
	columns := [4]any{}
	for i, cap := range [...]int{255, 48, 128, 32} {
		text := header[i+2]
		if len(text) > cap {
			return nil, al.Reject(al.Limit)
		}
		if text == "-" {
			continue
		}
		for _, ch := range []byte(text) {
			if ch < '!' || ch > '~' {
				return nil, al.Reject(al.Invalid)
			}
		}
		columns[i] = text
	}
	sd, msg, hasMessage := strings.Cut(rest, " ")
	if sd != "-" {
		return nil, al.Reject(al.Invalid)
	}
	var message any
	if hasMessage {
		for _, ch := range msg {
			if ch != '\t' && unicode.IsControl(ch) {
				return nil, al.Reject(al.Invalid)
			}
		}
		message = msg
	}
	return al.Inputs{"timestamp": stamp, "at": t.Unix(), "facility": priority / 8, "severity": priority % 8,
		"host": columns[0], "app": columns[1], "procid": columns[2], "msgid": columns[3], "message": message}, nil
}

func parseSyslogPriority(s string) (int64, bool) {
	if len(s) < 4 || len(s) > 6 || s[0] != '<' || !strings.HasSuffix(s, ">1") {
		return 0, false
	}
	text := s[1 : len(s)-2]
	n, e := strconv.ParseUint(text, 10, 8)
	return int64(n), e == nil && n <= 191 && strconv.FormatUint(n, 10) == text
}
