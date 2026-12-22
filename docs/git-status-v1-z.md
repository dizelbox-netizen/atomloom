# Decode an explicitly saved Git status v1 transcript

`git.decode_status_v1_z@1.0.0 {data:string} → records` takes canonical
padded standard Base64 for bytes already collected in Git porcelain v1
NUL-delimited format. It neither runs Git nor reads a path or repository.
It does not fetch, stage, modify, execute or open anything. Empty bytes yield
an empty array. Git itself may collect sensitive filenames: do not log or
share the input or output of a real inspection without reviewing it.

Each row has the exact UTF-8 `path`, `original_path` (null except for
rename/copy), literal one-character `index` and `worktree` columns, a
`kind` (`tracked`, `rename`, `copy`, `unmerged`, `untracked`, or
`ignored`), and `staged` / `unstaged` booleans. For ordinary tracked,
rename and copy rows, the flags mean the corresponding column is non-space.
A both-modified row counts in both categories. For unresolved, ignored and
untracked rows both flags are false; use `kind` to count those separately.
For rename/copy, the NUL-framed destination comes first on the wire;
`original_path` is the second path. Neither quoting nor an apparent arrow
inside a literal path is interpreted. Output preserves transcript order and
can contain the same path more than once, for example a staged deletion
and a newly recreated untracked file.

The closed profile admits ordinary `MTA` in the index with a worktree
space or `MTD`, `D` with a worktree space, and worktree `AMTD` with
index space. Index `R/C` admit worktree space or `MTD`; worktree `R/C`
require index space. Conflicts `DD/AU/UD/UA/DU/AA/UU`, plus
`??` and `!!`, are separately classified. It rejects headers, porcelain
v2, ordinary quoted output, unknown status combinations, absent NULs,
or missing rename paths. The Boolean flags do not assert readiness,
user approval, submodule state, or actual repository contents.

Paths are inert nonempty UTF-8 with strict POSIX slash components:
no leading slash and no empty, dot or dot-dot component. Backslashes and
Windows-looking labels are preserved as text, with no drive, path or project
resolution. Rename and copy rows with identical source and destination are
rejected. TAB, CR and LF are preserved byte-for-byte, while other Unicode
controls and invalid UTF-8 are rejected. No path normalization, file existence
test, shell escaping, or automatic coercion occurs. The default collapsed
trailing-slash `??` or `!!` directory entries are not supported. Collect
explicitly scoped, file-level output with `--untracked-files=all`; if including
ignored entries, also ensure they are file-level, or omit them. This profile
does not accept every possible `git status` output. Limits are 256 KiB decoded
transcript, 2,048 records, 4,096 bytes per path and 512 KiB encoded record
array. Any malformed tail fails the entire decoding without echoing paths.

See the official Git [porcelain v1 framing](https://git-scm.com/docs/git-status#_porcelain_format_version_1),
[short XY format](https://git-scm.com/docs/git-status#_short_format), and
[background refresh warning](https://git-scm.com/docs/git-status#_background_refresh).
V1 may fold submodule information into ordinary status codes; this decoder
does not infer submodule details.
