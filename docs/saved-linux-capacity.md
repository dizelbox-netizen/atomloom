# Saved Linux capacity measurements
Six pure v1 operations over caller-supplied saved text. ASCII letters/numbers/punctuation plus tabs, maximum 64 KiB per input, 256 nonblank lines and 2048 bytes per physical line; LF/CRLF. Exact nonnegative signed-int64 numerics; reject entire malformed/over-cap inputs. No execution or file/kernel access. This is static evidence, not observed resource availability or a capacity policy.

- linux.decode_saved_proc_limits: exact common Linux header with a closed roster of named limits and matching units. Soft/hard numeric or null for unlimited; no reordering or assumed relationship.
- linux.decode_saved_smaps_rollup: requires a recognizable six-token rollup heading with the rollup marker and Rss/Pss; converts selected kB fields by 1024 to byte counts, validates other ordinary kB fields then ignores them. Header paths/addresses are not returned.
- linux.decode_saved_schedstat: exactly three process-level scheduler fields (runtime nanoseconds, wait nanoseconds, timeslices), not per-CPU schedstat.
- linux.decode_saved_file_nr: exactly allocated, allocated-but-unused, and maximum handles; no subtraction or estimate.
- linux.decode_saved_df_posix_kib: exact standard English POSIX 1024-block heading, six nonspace fields per row, nonnegative numbers, literal percent integer (can exceed 100). Redacts filesystem and mount names; does not recompute capacity. Negative availability or whitespace paths are outside this profile.
- linux.decode_saved_cgroup_pids: three one-line inputs current, maximum, events for saved pids.current, pids.max and the conventional single max event counter. Numeric zero differs from null unlimited. Current may exceed maximum (the inputs can also come from distinct observations); this is not a jointly authenticated snapshot.

The synthetic composition at examples/saved-linux-capacity-measurements has an independent exact oracle: 3 kB = 3072 bytes, 2 kB = 2048 bytes, signed MaxInt64 remains exact, and finite-zero differs from unlimited.
