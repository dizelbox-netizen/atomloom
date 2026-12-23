package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
)

func registerSavedLinuxResource(r *al.Registry) error {
	for _, op := range []struct {
		name string
		kind al.Kind
		fn   func([]string) (any, error)
	}{
		{"linux.decode_saved_meminfo_bytes", al.Object, linuxMeminfo},
		{"linux.decode_saved_loadavg", al.Object, linuxLoadavg},
		{"linux.decode_saved_pressure", al.Records, linuxPressure},
		{"linux.decode_saved_cpu_max", al.Object, linuxCPUMax},
		{"linux.decode_saved_memory_events", al.Object, linuxMemoryEvents},
		{"linux.decode_saved_io_stat", al.Records, linuxIOStat},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s := in["text"].(string)
			if len(s) > 64<<10 {
				return nil, al.Reject(al.Limit)
			}
			if s == "" {
				return op.fn(nil)
			}
			lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
			if len(lines) > 256 {
				return nil, al.Reject(al.Limit)
			}
			for i, l := range lines {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if i < len(lines)-1 || strings.HasSuffix(s, "\n") {
					l = strings.TrimSuffix(l, "\r")
				}
				if len(l) > 2048 {
					return nil, al.Reject(al.Limit)
				}
				if l == "" || strings.IndexFunc(l, func(r rune) bool { return r != '\t' && (r < 32 || r > 126) }) >= 0 {
					return bad()
				}
				lines[i] = l
			}
			out, e := op.fn(lines)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return out, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func linuxUnsigned(s string) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}
func linuxHundredths(s string) (int64, bool) {
	a, b, ok := strings.Cut(s, ".")
	if !ok || len(b) != 2 || a == "" {
		return 0, false
	}
	return linuxUnsigned(a + b)
}
func linuxMeminfo(lines []string) (any, error) {
	wanted := map[string]string{"MemTotal": "total_bytes", "MemFree": "free_bytes", "MemAvailable": "available_bytes", "SwapTotal": "swap_total_bytes", "SwapFree": "swap_free_bytes", "Buffers": "buffers_bytes", "Cached": "cached_bytes"}
	out := al.Inputs{}
	seen := map[string]bool{}
	for _, l := range lines {
		k, r, ok := strings.Cut(l, ":")
		f := strings.Fields(r)
		if !ok || k == "" || strings.IndexFunc(k, func(c rune) bool {
			return !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '(' || c == ')')
		}) >= 0 || seen[k] || len(f) < 1 || len(f) > 2 {
			return bad()
		}
		seen[k] = true
		n, ok := linuxUnsigned(f[0])
		if !ok || (len(f) == 2 && f[1] != "kB") {
			return bad()
		}
		if field, ok := wanted[k]; ok {
			if len(f) != 2 || n > (1<<63-1)/1024 {
				return bad()
			}
			out[field] = n * 1024
		}
	}
	if !seen["MemTotal"] {
		return bad()
	}
	return out, nil
}
func linuxLoadavg(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	f := strings.Fields(lines[0])
	if len(f) != 5 {
		return bad()
	}
	a, aok := linuxHundredths(f[0])
	b, bok := linuxHundredths(f[1])
	c, cok := linuxHundredths(f[2])
	x, y, slash := strings.Cut(f[3], "/")
	r, rok := linuxUnsigned(x)
	t, tok := linuxUnsigned(y)
	_, pid := linuxUnsigned(f[4])
	if !aok || !bok || !cok || !slash || !rok || !tok || !pid || r > t {
		return bad()
	}
	return al.Inputs{"load1_hundredths": a, "load5_hundredths": b, "load15_hundredths": c, "runnable_entities": r, "total_entities": t}, nil
}
func linuxPressure(lines []string) (any, error) {
	if len(lines) < 1 || len(lines) > 2 {
		return bad()
	}
	out := []any{}
	seen := map[string]bool{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 5 || f[0] != "some" && f[0] != "full" || seen[f[0]] {
			return bad()
		}
		seen[f[0]] = true
		row := al.Inputs{"scope": f[0]}
		for i, k := range []string{"avg10", "avg60", "avg300", "total"} {
			a, b, ok := strings.Cut(f[i+1], "=")
			if !ok || a != k {
				return bad()
			}
			n, v := linuxHundredths(b)
			if k == "total" {
				n, v = linuxUnsigned(b)
				row["total_microseconds"] = n
			} else {
				if n > 10000 {
					return bad()
				}
				row[k+"_hundredths_percent"] = n
			}
			if !v {
				return bad()
			}
		}
		out = append(out, row)
	}
	if !seen["some"] {
		return bad()
	}
	return out, nil
}
func linuxCPUMax(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	f := strings.Fields(lines[0])
	if len(f) != 2 {
		return bad()
	}
	period, ok := linuxUnsigned(f[1])
	if !ok || period == 0 {
		return bad()
	}
	var quota any
	if f[0] != "max" {
		q, ok := linuxUnsigned(f[0])
		if !ok || q == 0 {
			return bad()
		}
		quota = q
	}
	return al.Inputs{"quota_microseconds": quota, "period_microseconds": period}, nil
}
func linuxMemoryEvents(lines []string) (any, error) {
	out := al.Inputs{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 2 {
			return bad()
		}
		switch f[0] {
		case "low", "high", "max", "oom", "oom_kill", "oom_group_kill", "sock_throttled":
		default:
			return bad()
		}
		if _, exists := out[f[0]]; exists {
			return bad()
		}
		n, ok := linuxUnsigned(f[1])
		if !ok {
			return bad()
		}
		out[f[0]] = n
	}
	for _, k := range []string{"low", "high", "max", "oom", "oom_kill"} {
		if _, ok := out[k]; !ok {
			return bad()
		}
	}
	return out, nil
}
func linuxIOStat(lines []string) (any, error) {
	out := []any{}
	seen := map[[2]int64]bool{}
	for i, l := range lines {
		f := strings.Fields(l)
		if len(f) < 2 {
			return bad()
		}
		a, b, colon := strings.Cut(f[0], ":")
		major, mok := linuxUnsigned(a)
		minor, nok := linuxUnsigned(b)
		key := [2]int64{major, minor}
		if !colon || !mok || !nok || seen[key] {
			return bad()
		}
		seen[key] = true
		row := al.Inputs{"ordinal": int64(i)}
		for _, field := range f[1:] {
			k, v, ok := strings.Cut(field, "=")
			if !ok {
				return bad()
			}
			switch k {
			case "rbytes", "wbytes", "rios", "wios", "dbytes", "dios":
			default:
				return bad()
			}
			if _, exists := row[k]; exists {
				return bad()
			}
			n, ok := linuxUnsigned(v)
			if !ok {
				return bad()
			}
			row[k] = n
		}
		out = append(out, row)
	}
	return out, nil
}
