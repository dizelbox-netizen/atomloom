# Saved CI measurements
Six pure v1 atoms accept caller-supplied saved text and return structured measurements. Maximum 64 KiB UTF-8, 512 nonblank physical lines and 4096 bytes per line; LF or CRLF. No command, host, filesystem or network action. Unknown out-of-profile rows cause full refusal rather than selective skipping.

- test.decode_saved_ctest_progress: selected CTest completion lines only, no banners or timing summary. Unique test number validated then omitted. Ordered partial progress allowed with stable declared total; milliseconds exact with up to three decimal places in source seconds.
- test.decode_saved_libtest_rows: selected Cargo/libtest result lines, not banners/summaries, exact ok/FAILED/ignored plus optional ignored reason. Duplicate names refused and names/reasons never returned.
- build.decode_saved_eslint_compact: selected compact rule-diagnostic rows only; positive line and column, with parenthesized rule ID. No messages, rules or locations beyond line/column. Fatal/no-rule lines are outside the profile.
- build.decode_saved_mypy_summary: one exact English success or failure summary; validated counts only.
- build.decode_saved_lcov_lines: explicit line-only SF/DA/LF/LH/end_of_record subset, unique source names and line numbers, optional LF/LH counts must match. Reject checksum, function, branch and test-name rows rather than drop them. Source identities omitted, row/ordinal and exact hit count retained.
- logs.decode_saved_docker_json_metadata: plain JSON lines containing log/stream/time only, strict UTF-8 decoded log (U+FFFD refused), UTC RFC3339 with up to 9 fractional digits; normalized UTC time, stdout/stderr and decoded log UTF-8 length only. No log body, attrs, correlation, transport or provenance claims.

The named example has hand-derived expected rows and exact positive and negative CLI checks for authored and compiled portable representations.
