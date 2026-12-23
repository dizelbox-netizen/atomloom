# Audit a temporal research split

Before scoring a frozen research candidate, check whether the declared
training, calibration and holdout observations are separate and were known
at their own decision cutoff. This formula is a conservative preflight
for a chronological, non-overlapping split. It neither fits a candidate
nor calculates performance.

## Run locally

With a trusted AtomLoom CLI, run either formula representation from this
directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

The text and JSON are the same editable sequence of 61 atom calls. There is
no scenario-specific Go handler. To repeat all 12 acceptance cases, pin the
trusted native CLI's SHA-256 before running:

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The bundled inputs are **fictional**, not real market observations. The
first has two cross-partition overlaps, one duplicate identifier across
partitions, one late availability timestamp and two chronology violations.
The clean input has touching, not overlapping, time windows and is eligible
for review. The reversed input has no overlap but the chronological order
is wrong.

## Input

The formula has two typed inputs: `rows:records`, `witness_limit:int64`.
Supply a single list of rows with these fields:

| Field | Type and meaning |
| --- | --- |
| partition | string: exactly `train`, `calibration`, or `holdout` |
| id | nonempty string, at most 64 bytes; exact stable identity, unique within a partition |
| start, end | int64; nonempty half-open information window `[start,end)` |
| observed | int64; instant the declared information was observed |
| available | int64; instant it became usable |
| decision | int64; decision cutoff for that row |

All clocks use one caller-supplied unit and time basis. The information
window must cover the full relevant data dependency, not only the final
observation's timestamp. The formula applies the conservative policy
`end <= observed <= available <= decision`. It also requires every earlier
partition's last decision to be no later than the next partition's first
information-window start, even when none of the information windows overlap.
Each partition is nonempty, at most 256 rows. The underlying pair operation
rejects too many overlap pairs (4,096 per comparison) or oversized results
instead of truncating; the integer-relation audit witness limit is 0–64.
An unsupported or empty role, duplicate ID within one partition, malformed
window, or missing field required for ordering can reject execution outright.
Rejected or incomplete results are not eligible.

## Output

- `eligible_for_review:bool`: true only if all three partitions are populated,
  all as-of checks pass, no exact ID or interval crosses partitions, and both
  chronological comparisons pass.
- `as_of:object`: total checks/failures and bounded one-based row/rule witnesses.
  Rules 1, 2 and 3 mean the three inequalities above, in order. Even when
  `witness_limit=0`, failure counts still prevent eligibility.
- `train_count`, `calibration_count`, `holdout_count`: int64 counts.
- Each pair of roles has `*_overlaps:records` with exact IDs and intersection
  bounds/duration, and `*_duplicate_ids:records` with repeated exact IDs.
- `train_before_calibration:bool`, `calibration_before_holdout:bool`: the
  two decision-to-next-window chronology checks.

A true result does not establish research independence or validate provenance.
The caller must supply verified source chronology, complete dependency windows
(including outcome horizons where relevant), stable IDs, and a frozen split.
Identity aliases, concealed shared entities, unknown revisions, omitted
dependency history and incorrectly supplied timestamps can still cause leakage.
The formula does not evaluate statistical quality or make trading decisions.
