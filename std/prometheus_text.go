package std

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const prometheusTextMaxBytes = 256 << 10

var (
	promMetricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*`)
	promLabelName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*`)
	promDecimal    = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
	promTimestamp  = regexp.MustCompile(`^[+-]?[0-9]+$`)
)

func registerPrometheusText(r *al.Registry) error {
	return add(r, "metrics.prometheus_text_samples", al.Ports{"text": al.String}, al.Records, prometheusTextSamples)
}

func promQuoted(raw string) (string, string, error) {
	if raw == "" || raw[0] != '"' {
		return "", "", al.Reject(al.Invalid)
	}
	var value strings.Builder
	for i := 1; i < len(raw); i++ {
		switch c := raw[i]; c {
		case '"':
			return value.String(), raw[i+1:], nil
		case '\\':
			i++
			if i >= len(raw) {
				return "", "", al.Reject(al.Invalid)
			}
			switch raw[i] {
			case 'n':
				value.WriteByte('\n')
			case '"', '\\':
				value.WriteByte(raw[i])
			default:
				return "", "", al.Reject(al.Invalid)
			}
		default:
			value.WriteByte(c)
		}
	}
	return "", "", al.Reject(al.Invalid)
}

func promTrim(raw string) string { return strings.TrimLeft(raw, " \t") }

func promLabels(raw string) (al.Inputs, string, error) {
	labels := al.Inputs{}
	for raw = promTrim(raw); raw != ""; raw = promTrim(raw) {
		if raw[0] == '}' {
			return labels, raw[1:], nil
		}
		if len(labels) == 32 {
			return nil, "", al.Reject(al.Limit)
		}
		name := promLabelName.FindString(raw)
		if name == "" {
			return nil, "", al.Reject(al.Invalid)
		}
		if _, exists := labels[name]; exists {
			return nil, "", al.Reject(al.Invalid)
		}
		raw = promTrim(raw[len(name):])
		if raw == "" || raw[0] != '=' {
			return nil, "", al.Reject(al.Invalid)
		}
		value, tail, e := promQuoted(promTrim(raw[1:]))
		if e != nil {
			return nil, "", e
		}
		labels[name] = value
		raw = promTrim(tail)
		if raw == "" || (raw[0] != ',' && raw[0] != '}') {
			return nil, "", al.Reject(al.Invalid)
		}
		if raw[0] == ',' {
			raw = raw[1:]
		}
	}
	return nil, "", al.Reject(al.Invalid)
}

func promSample(raw string) (al.Inputs, string, error) {
	metric := promMetricName.FindString(raw)
	if metric == "" {
		return nil, "", al.Reject(al.Invalid)
	}
	tail := raw[len(metric):]
	labels := al.Inputs{}
	if strings.HasPrefix(tail, "{") {
		var e error
		labels, tail, e = promLabels(tail[1:])
		if e != nil {
			return nil, "", e
		}
	}
	if tail == "" || len(promTrim(tail)) == len(tail) {
		return nil, "", al.Reject(al.Invalid)
	}
	fields := strings.FieldsFunc(tail, func(c rune) bool { return c == ' ' || c == '\t' })
	if len(fields) < 1 || len(fields) > 2 || !promDecimal.MatchString(fields[0]) {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(fields[0]) > 128 {
		return nil, "", al.Reject(al.Limit)
	}
	var timestamp any
	if len(fields) == 2 {
		if !promTimestamp.MatchString(fields[1]) {
			return nil, "", al.Reject(al.Invalid)
		}
		t, e := strconv.ParseInt(fields[1], 10, 64)
		if e != nil {
			return nil, "", al.Reject(al.Invalid)
		}
		timestamp = t
	}
	key, e := json.Marshal([]any{metric, labels})
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	return al.Inputs{"metric": metric, "labels": labels, "value": fields[0], "timestamp_ms": timestamp}, string(key), nil
}

func prometheusTextSamples(in al.Inputs) (any, error) {
	raw := in["text"].(string)
	if len(raw) > prometheusTextMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(raw) {
		return nil, al.Reject(al.Invalid)
	}
	result := []any{}
	seen := map[string]bool{}
	lineNo := 0
	for raw != "" {
		line, tail, lf := strings.Cut(raw, "\n")
		raw = tail
		lineNo++
		if lineNo > 4096 || len(line) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		if lf {
			line = strings.TrimSuffix(line, "\r")
		}
		for _, b := range line {
			if (b < 0x20 && b != '\t') || b == 0x7f {
				return nil, al.Reject(al.Invalid)
			}
		}
		line = promTrim(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.TrimSpace(promTrim(line[1:])) == "EOF" {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		if len(result) == 2048 {
			return nil, al.Reject(al.Limit)
		}
		row, key, e := promSample(line)
		if e != nil {
			return nil, e
		}
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		result = append(result, row)
	}
	return result, nil
}
