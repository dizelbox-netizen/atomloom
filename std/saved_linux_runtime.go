package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strconv"
	"strings"
)

func registerSavedLinuxRuntime(r *al.Registry) error {
	for _, op := range []struct {
		name string
		kind al.Kind
		fn   func([]string) (any, error)
	}{
		{"linux.decode_saved_statm_pages", al.Object, savedLinuxStatm},
		{"linux.decode_saved_uptime_ticks", al.Object, savedLinuxUptime},
		{"linux.decode_saved_net_dev", al.Records, savedLinuxNetDev},
		{"linux.decode_saved_diskstats", al.Records, savedLinuxDiskstats},
		{"linux.decode_saved_cpu_stat", al.Object, savedLinuxCPUStat},
		{"linux.decode_saved_memory_stat_bytes", al.Object, savedLinuxMemoryStat},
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
func runtimeNumber(s string) (int64, bool) {
	if s == "" || strings.IndexFunc(s, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil
}
func runtimeFields(values, keys []string) (al.Inputs, bool) {
	if len(values) != len(keys) {
		return nil, false
	}
	out := al.Inputs{}
	for i, s := range values {
		n, ok := runtimeNumber(s)
		if !ok {
			return nil, false
		}
		out[keys[i]] = n
	}
	return out, true
}
func savedLinuxStatm(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	row, ok := runtimeFields(strings.Fields(lines[0]), []string{"size_pages", "resident_pages", "shared_pages", "text_pages", "library_pages", "data_pages", "dirty_pages"})
	if !ok {
		return bad()
	}
	return row, nil
}
func savedLinuxUptime(lines []string) (any, error) {
	if len(lines) != 1 {
		return bad()
	}
	f := strings.Fields(lines[0])
	if len(f) != 2 {
		return bad()
	}
	for i, s := range f {
		a, b, ok := strings.Cut(s, ".")
		if !ok || a == "" || len(b) != 2 {
			return bad()
		}
		f[i] = a + b
	}
	row, ok := runtimeFields(f, []string{"uptime_centiseconds", "aggregate_idle_centiseconds"})
	if !ok {
		return bad()
	}
	return row, nil
}
func savedLinuxNetDev(lines []string) (any, error) {
	if len(lines) < 2 || strings.Join(strings.Fields(strings.ReplaceAll(lines[0], "|", " | ")), " ") != "Inter- | Receive | Transmit" ||
		strings.Join(strings.Fields(strings.ReplaceAll(lines[1], "|", " | ")), " ") != "face | bytes packets errs drop fifo frame compressed multicast | bytes packets errs drop fifo colls carrier compressed" {
		return bad()
	}
	out := []any{}
	seen := map[string]bool{}
	for i, l := range lines[2:] {
		name, data, ok := strings.Cut(l, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" || len(name) > 64 || strings.ContainsAny(name, " \t|") || seen[name] {
			return bad()
		}
		seen[name] = true
		row, ok := runtimeFields(strings.Fields(data), []string{"rx_bytes", "rx_packets", "rx_errors", "rx_dropped", "rx_fifo", "rx_frame", "rx_compressed", "rx_multicast", "tx_bytes", "tx_packets", "tx_errors", "tx_dropped", "tx_fifo", "tx_collisions", "tx_carrier", "tx_compressed"})
		if !ok {
			return bad()
		}
		row["ordinal"] = int64(i)
		out = append(out, row)
	}
	return out, nil
}
func savedLinuxDiskstats(lines []string) (any, error) {
	out := []any{}
	seen := map[[2]int64]bool{}
	keys := []string{"reads_completed", "reads_merged", "sectors_read", "read_milliseconds", "writes_completed", "writes_merged", "sectors_written", "write_milliseconds", "in_progress", "io_milliseconds", "weighted_io_milliseconds", "discards_completed", "discards_merged", "sectors_discarded", "discard_milliseconds", "flushes_completed", "flush_milliseconds"}
	for i, l := range lines {
		f := strings.Fields(l)
		if len(f) != 14 && len(f) != 18 && len(f) != 20 {
			return bad()
		}
		a, aok := runtimeNumber(f[0])
		b, bok := runtimeNumber(f[1])
		id := [2]int64{a, b}
		if !aok || !bok || seen[id] || len(f[2]) > 64 {
			return bad()
		}
		seen[id] = true
		row, ok := runtimeFields(f[3:], keys[:len(f)-3])
		if !ok {
			return bad()
		}
		row["ordinal"] = int64(i)
		out = append(out, row)
	}
	return out, nil
}
func savedLinuxCPUStat(lines []string) (any, error) {
	out := al.Inputs{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 2 {
			return bad()
		}
		switch f[0] {
		case "usage_usec", "user_usec", "system_usec", "nr_periods", "nr_throttled", "throttled_usec", "nr_bursts", "burst_usec", "nice_usec", "core_sched.force_idle_usec":
		default:
			return bad()
		}
		if _, dup := out[f[0]]; dup {
			return bad()
		}
		n, ok := runtimeNumber(f[1])
		if !ok {
			return bad()
		}
		out[f[0]] = n
	}
	for _, k := range []string{"usage_usec", "user_usec", "system_usec"} {
		if _, ok := out[k]; !ok {
			return bad()
		}
	}
	return out, nil
}
func savedLinuxMemoryStat(lines []string) (any, error) {
	wanted := map[string]bool{"anon": true, "file": true, "kernel": true, "kernel_stack": true, "pagetables": true, "sock": true, "shmem": true, "swapcached": true, "slab": true, "slab_reclaimable": true, "slab_unreclaimable": true, "active_anon": true, "inactive_anon": true, "active_file": true, "inactive_file": true}
	out := al.Inputs{}
	seen := map[string]bool{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 2 || strings.IndexFunc(f[0], func(c rune) bool { return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') }) >= 0 || seen[f[0]] {
			return bad()
		}
		seen[f[0]] = true
		n, ok := runtimeNumber(f[1])
		if !ok {
			return bad()
		}
		if wanted[f[0]] {
			out[f[0]+"_bytes"] = n
		}
	}
	if !seen["anon"] || !seen["file"] {
		return bad()
	}
	return out, nil
}
