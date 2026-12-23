package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
)

func registerSavedLinuxCapacity(r *al.Registry) error {
	for _, op := range []struct {
		name string
		kind al.Kind
		fn   func([]string) (any, error)
	}{
		{"linux.decode_saved_proc_limits", al.Records, decodeCapacityProcLimits},
		{"linux.decode_saved_smaps_rollup", al.Object, decodeCapacitySmaps},
		{"linux.decode_saved_schedstat", al.Object, decodeCapacitySched},
		{"linux.decode_saved_file_nr", al.Object, decodeCapacityFiles},
		{"linux.decode_saved_df_posix_kib", al.Records, decodeCapacityDF},
		{"linux.decode_saved_cgroup_pids", al.Object, decodeCapacityPIDs},
	} {
		ports := al.Ports{"text": al.String}
		if op.name == "linux.decode_saved_cgroup_pids" {
			ports = al.Ports{"current": al.String, "maximum": al.String, "events": al.String}
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: ports, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			var lines []string
			for _, k := range []string{"text", "current", "maximum", "events"} {
				raw, exists := in[k]
				if !exists {
					continue
				}
				s := raw.(string)
				if len(s) > 64<<10 {
					return nil, al.Reject(al.Limit)
				}
				if s == "" {
					continue
				}
				part := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
				if k != "text" && len(part) != 1 {
					return bad()
				}
				if len(lines)+len(part) > 256 {
					return nil, al.Reject(al.Limit)
				}
				for i, l := range part {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					if i < len(part)-1 || strings.HasSuffix(s, "\n") {
						l = strings.TrimSuffix(l, "\r")
					}
					if len(l) > 2048 {
						return nil, al.Reject(al.Limit)
					}
					if strings.TrimSpace(l) == "" || strings.IndexFunc(l, func(r rune) bool { return r != '\t' && (r < 32 || r > 126) }) >= 0 {
						return bad()
					}
					lines = append(lines, l)
				}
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
func capacityNumber(s string) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}
func capacityFields(lines []string, keys ...string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	f := strings.Fields(lines[0])
	if len(f) != len(keys) {
		return bad()
	}
	row := al.Inputs{}
	for i, k := range keys {
		n, ok := capacityNumber(f[i])
		if !ok {
			return bad()
		}
		row[k] = n
	}
	return row, nil
}
func decodeCapacitySched(lines []string) (any, error) {
	return capacityFields(lines, "runtime_nanoseconds", "runqueue_wait_nanoseconds", "timeslices")
}
func decodeCapacityFiles(lines []string) (any, error) {
	return capacityFields(lines, "allocated_handles", "unused_allocated_handles", "maximum_handles")
}
func decodeCapacityPIDs(lines []string) (any, error) {
	if len(lines) != 3 {
		return bad()
	}
	a, b, f := strings.Fields(lines[0]), strings.Fields(lines[1]), strings.Fields(lines[2])
	if len(a) != 1 || len(b) != 1 || len(f) != 2 || f[0] != "max" {
		return bad()
	}
	n, ok := capacityNumber(a[0])
	count, cok := capacityNumber(f[1])
	if !ok || !cok {
		return bad()
	}
	var maximum any
	if b[0] != "max" {
		v, vok := capacityNumber(b[0])
		if !vok {
			return bad()
		}
		maximum = v
	}
	return al.Inputs{"current_tasks": n, "maximum_tasks": maximum, "max_events": count}, nil
}
func decodeCapacityProcLimits(lines []string) (any, error) {
	if len(lines) < 1 || strings.Join(strings.Fields(lines[0]), " ") != "Limit Soft Limit Hard Limit Units" {
		return bad()
	}
	expected := map[string]string{"Max cpu time": "seconds", "Max file size": "bytes", "Max data size": "bytes", "Max stack size": "bytes", "Max core file size": "bytes", "Max resident set": "bytes", "Max processes": "processes", "Max open files": "files", "Max locked memory": "bytes", "Max address space": "bytes", "Max file locks": "locks", "Max pending signals": "signals", "Max msgqueue size": "bytes", "Max nice priority": "", "Max realtime priority": "", "Max realtime timeout": "us"}
	out := []any{}
	seen := map[string]bool{}
	bound := func(v string) (any, bool) {
		if v == "unlimited" {
			return nil, true
		}
		n, ok := capacityNumber(v)
		return n, ok
	}
	for i, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) < 4 {
			return bad()
		}
		name := strings.Join(f[:len(f)-2], " ")
		unit, known := expected[name]
		end := len(f)
		if !known {
			if len(f) < 5 {
				return bad()
			}
			name = strings.Join(f[:len(f)-3], " ")
			unit, known = expected[name]
			if !known || unit == "" || unit != f[len(f)-1] {
				return bad()
			}
			end--
		} else if unit != "" {
			return bad()
		}
		if seen[name] {
			return bad()
		}
		seen[name] = true
		soft, a := bound(f[end-2])
		hard, b := bound(f[end-1])
		if !a || !b {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "limit": name, "unit": unit, "soft": soft, "hard": hard})
	}
	return out, nil
}
func decodeCapacitySmaps(lines []string) (any, error) {
	wanted := map[string]bool{"Rss": true, "Pss": true, "Shared_Clean": true, "Shared_Dirty": true, "Private_Clean": true, "Private_Dirty": true, "Swap": true, "SwapPss": true}
	if len(lines) < 1 || !strings.HasSuffix(lines[0], " [rollup]") {
		return bad()
	}
	// Header is never returned: only its rollup marker and fixed field count matter here.
	h := strings.Fields(lines[0])
	if len(h) != 6 || h[5] != "[rollup]" {
		return bad()
	}
	out := al.Inputs{}
	seen := map[string]bool{}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) != 3 || f[2] != "kB" || !strings.HasSuffix(f[0], ":") {
			return bad()
		}
		key := strings.TrimSuffix(f[0], ":")
		if key == "" || strings.IndexFunc(key, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_')
		}) >= 0 || seen[key] {
			return bad()
		}
		seen[key] = true
		n, ok := capacityNumber(f[1])
		if !ok {
			return bad()
		}
		if wanted[key] {
			if n > (1<<63-1)/1024 {
				return bad()
			}
			out[key+"_bytes"] = n * 1024
		}
	}
	if !seen["Rss"] || !seen["Pss"] {
		return bad()
	}
	return out, nil
}
func decodeCapacityDF(lines []string) (any, error) {
	if len(lines) < 1 || strings.Join(strings.Fields(lines[0]), " ") != "Filesystem 1024-blocks Used Available Capacity Mounted on" {
		return bad()
	}
	out := []any{}
	for i, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) != 6 || !strings.HasSuffix(f[4], "%") {
			return bad()
		}
		size, a := capacityNumber(f[1])
		used, b := capacityNumber(f[2])
		available, c := capacityNumber(f[3])
		pct, d := capacityNumber(strings.TrimSuffix(f[4], "%"))
		if !a || !b || !c || !d {
			return bad()
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "total_kib": size, "used_kib": used, "available_kib": available, "capacity_percent": pct})
	}
	return out, nil
}
