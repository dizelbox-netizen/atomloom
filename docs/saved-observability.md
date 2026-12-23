# Offline, redacted development evidence

These pure operations consume only saved data. They never start a test,
run Git, read a path, schedule a retry, contact a server or prove the
provenance or completeness of a recording. Row positions are zero-based;
only ordinals, counts, flags and fixed labels are returned. Treat the inputs
themselves as potentially private.

| Operation (all @1.0.0) | Typed input | Closed behavior |
| --- | --- | --- |
| build.audit_go_coverprofile | text: string | Narrow Go coverprofile: mode set/count/atomic, LF, nonempty numbered block ranges, nonnegative counts, positive statement totals. Rejects duplicate exact path+range rather than merging profiles. Reports file/block/statement totals and positively covered blocks/statements; sums must fit int64. It does not discover omitted files, verify source positions or report line/function coverage. |
| test.audit_go_test_json | text: string | Narrow, package-attributed Go test JSONL profile: optional Time label, required Action/Package, optional Test, nonnegative decimal Elapsed on terminal events only, and Output strings only on output events. Tracks named tests through run/pause/cont and one terminal event and packages through start and one terminal event; packages may interleave, open tails stay open. Unsupported builder events, repetitions of the same package/test identity, finishing a package while a named test remains open, and extra keys are refused. U+FFFD is refused to avoid collapsing malformed surrogate escapes into identifiers. Reports failure event and open-test start ordinals; does not report duration or reconcile package status with underlying results. |
| trace.audit_parent_relationships | rows: records of id:string, parent:string-or-null, start:int64, end:int64 | Unique IDs, inclusive endpoint comparison (start ≤ end). Flags missing captured parents, child intervals outside captured parent intervals, and exact cycle members (not ancestors pointing into cycles). Same captured clock/unit is caller's responsibility; absence and containment do not establish completeness or causality. |
| logs.audit_failure_episodes_int | rows: records of stream:string, at:int64, failed:bool; max_gap:int64 | Tracks caller-labeled failure runs per stream in capture order, nondecreasing per-stream ticks. Consecutive failures within the inclusive gap extend a run; observed nonfailure within gap closes as recovered, any later observation outside gap closes as gap, recording tail remains open. Returns first/last ordinal and count, never a duration or proof of recovery after a gap. |
| git.audit_unmerged_stages | rows: records of path:string, stage:int64, mode:string | Caller-normalized saved Git index stages 1/base, 2/ours, 3/theirs; regular, executable, symlink and submodule modes only. Exact path bytes grouped without normalization, duplicate stage refused, first-seen group order retained. Reports captured side presence and ours/theirs mode disagreement only. No object IDs accepted, no checkout, no content/rename assessment and no automatic resolution. |
| http.audit_saved_retry_attempts_int | rows: records of request:string, attempt:int64, at:int64, retryable:bool; min_delay:int64 | One-based positive attempt numbers strictly increase per request, ticks nondecreasing. Records starting or interior numbering gaps, consecutive retryable intervals below supplied delay (equality passes), successors to a caller-labeled nonretryable observation, and retryable last-observed rows. It infers neither HTTP safety/idempotency nor eligibility, and does not fill gaps or recommend retrying anything. |

Text is limited to 128 KiB UTF-8. Reports admit at most 512 records or text
entries (plus the single coverprofile header), and accepted identity labels
are nonempty, at most 512 bytes and contain no control characters. Closed
row shapes, malformed input and caps fail without partial results.
