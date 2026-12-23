package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
)

func registerSavedToolMeasurements(r *al.Registry) error {
	for _, op := range []struct {
		name string
		kind al.Kind
		fn   func([]string) (any, error)
	}{
		{"build.decode_saved_go_benchmark", al.Records, savedGoBenchmark},
		{"build.decode_saved_ninja_stats", al.Records, savedNinjaStats},
		{"build.decode_saved_posix_time", al.Object, savedPOSIXTime},
		{"test.decode_saved_pytest_counts", al.Object, savedPytestCounts},
		{"build.decode_saved_du_kib", al.Records, savedDUKiB},
		{"linux.decode_saved_vmstat_rows", al.Records, savedVMStatRows},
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
				if strings.TrimSpace(l) == "" || strings.IndexFunc(l, func(r rune) bool { return r != '\t' && (r < 32 || r > 126) }) >= 0 {
					return bad()
				}
				lines[i] = l
			}
			v, e := op.fn(lines)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}
func toolUnsigned(s string) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}

// A fixed-point calculation with no floating conversion or rounding.
func toolScaled(s string, places int) (int64, bool) {
	a, b, point := strings.Cut(s, ".")
	if a == "" || len(b) > places || point && b == "" {
		return 0, false
	}
	return toolUnsigned(a + b + strings.Repeat("0", places-len(b)))
}
func savedGoBenchmark(lines []string) (any, error) {
	rows := []any{}
	for i, l := range lines {
		f := strings.Fields(l)
		if len(f) < 4 || len(f) > 10 || len(f)%2 != 0 || !strings.HasPrefix(f[0], "Benchmark") || len(f[0]) == len("Benchmark") {
			return bad()
		}
		n, ok := toolUnsigned(f[1])
		if !ok || n == 0 {
			return bad()
		}
		row := al.Inputs{"ordinal": int64(i), "iterations": n}
		for j := 2; j < len(f); j += 2 {
			var k string
			var scale int
			switch f[j+1] {
			case "ns/op":
				k = "picoseconds_per_op"
				scale = 3
			case "B/op":
				k = "bytes_per_op"
			case "allocs/op":
				k = "allocations_per_op"
			case "MB/s":
				k = "decimal_bytes_per_second"
				scale = 6
			default:
				return bad()
			}
			if _, exists := row[k]; exists {
				return bad()
			}
			v, ok := toolScaled(f[j], scale)
			if !ok {
				return bad()
			}
			row[k] = v
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func savedNinjaStats(lines []string) (any, error) {
	if len(lines) < 1 || strings.Join(strings.Fields(lines[0]), " ") != "metric count avg (us) total (ms)" {
		return bad()
	}
	rows := []any{}
	seen := map[string]bool{}
	for i, l := range lines[1:] {
		f := strings.Fields(l)
		n := len(f)
		if n < 4 {
			return bad()
		}
		metric := strings.Join(f[:n-3], " ")
		if seen[metric] {
			return bad()
		}
		seen[metric] = true
		count, a := toolUnsigned(f[n-3])
		avg, b := toolScaled(f[n-2], 3)
		total, c := toolScaled(f[n-1], 6)
		if !a || !b || !c {
			return bad()
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "count": count, "average_nanoseconds": avg, "total_nanoseconds": total})
	}
	return rows, nil
}
func savedPOSIXTime(lines []string) (any, error) {
	if len(lines) != 3 {
		return bad()
	}
	out := al.Inputs{}
	for i, key := range []string{"real", "user", "sys"} {
		f := strings.Fields(lines[i])
		if len(f) != 2 || f[0] != key {
			return bad()
		}
		v, ok := toolScaled(f[1], 6)
		if !ok {
			return bad()
		}
		out[key+"_microseconds"] = v
	}
	return out, nil
}
func savedPytestCounts(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(lines[0]), "="))
	summary, duration, ok := strings.Cut(s, " in ")
	if !ok || !strings.HasSuffix(duration, "s") {
		return bad()
	}
	time, ok := toolScaled(strings.TrimSuffix(duration, "s"), 6)
	if !ok {
		return bad()
	}
	out := al.Inputs{"duration_microseconds": time}
	if summary == "no tests ran" {
		out["no_tests_ran"] = true
		return out, nil
	}
	out["no_tests_ran"] = false
	for _, p := range strings.Split(summary, ",") {
		f := strings.Fields(p)
		if len(f) != 2 {
			return bad()
		}
		key := f[1]
		switch key {
		case "passed", "failed", "skipped", "deselected", "xfailed", "xpassed", "rerun":
		case "error", "errors":
			key = "errors"
		case "warning", "warnings":
			key = "warnings"
		default:
			return bad()
		}
		if _, exists := out[key]; exists {
			return bad()
		}
		n, ok := toolUnsigned(f[0])
		if !ok {
			return bad()
		}
		out[key] = n
	}
	return out, nil
}
func savedDUKiB(lines []string) (any, error) {
	rows := []any{}
	for i, l := range lines {
		size, path, ok := strings.Cut(l, "\t")
		n, valid := toolUnsigned(size)
		if !ok || !valid || path == "" || strings.Contains(path, "\t") {
			return bad()
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "allocated_kib": n})
	}
	return rows, nil
}
func savedVMStatRows(lines []string) (any, error) {
	if len(lines) < 2 || strings.Join(strings.Fields(lines[0]), " ") != "procs -----------memory---------- ---swap-- -----io---- -system-- -------cpu-------" ||
		strings.Join(strings.Fields(lines[1]), " ") != "r b swpd free buff cache si so bi bo in cs us sy id wa st" {
		return bad()
	}
	rows := []any{}
	for i, l := range lines[2:] {
		f := strings.Fields(l)
		if len(f) != 17 {
			return bad()
		}
		row := al.Inputs{"ordinal": int64(i)}
		for j, k := range []string{"runnable", "blocked", "swapped", "free", "buffers", "cache", "swap_in", "swap_out", "blocks_in", "blocks_out", "interrupts", "context_switches", "user_percent", "system_percent", "idle_percent", "io_wait_percent", "stolen_percent"} {
			n, ok := toolUnsigned(f[j])
			if !ok || j >= 12 && n > 100 {
				return bad()
			}
			row[k] = n
		}
		rows = append(rows, row)
	}
	return rows, nil
}
