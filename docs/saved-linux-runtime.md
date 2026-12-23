# Saved Linux runtime measurements
Six pure v1 transforms accept a text string, bounded to 64 KiB printable ASCII plus tabs, 256 nonblank physical lines, 2048 bytes per line, LF or CRLF. Counters are exact nonnegative signed-int64. Whole-input refusal on malformed/unsupported inputs. No host/kernel/file probes, commands, network, or rate inference.

- linux.decode_saved_statm_pages: exactly seven Linux statm fields, retaining native page counts including legacy fields, without assuming a page size.
- linux.decode_saved_uptime_ticks: two seconds fields at exactly two decimal places to centiseconds. Aggregate idle can exceed uptime.
- linux.decode_saved_net_dev: exact ordinary two-line header; 16 counters per interface, retains row ordinals rather than names.
- linux.decode_saved_diskstats: 11 core fields, optionally 4 discard fields and then 2 flush fields; preserves units, does not convert sectors to bytes. Duplicate numeric devices refused; identities omitted. Empty input returns empty rows.
- linux.decode_saved_cpu_stat: cgroup v2 usage/user/system microseconds required; closed roster of optional scheduler counters, no arithmetic relationship asserted.
- linux.decode_saved_memory_stat_bytes: selected cgroup v2 byte counters with anon and file required; other syntactically valid lines ignored, no additive claim.

See examples/saved-linux-runtime-measurements for a hand-derived exact independent oracle, native authored/portable parity and six full refusals.
