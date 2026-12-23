# Compare two frozen formulas across historical windows

This offline toy checks two explicitly selected formulas against six fictional
readings in two half-open windows. The candidate improves one case in the
first window and regresses on one in the second. Results are reported by
window, not pooled. The command does not choose a winner, train, rerank,
publish, or apply a change.

Run the example with an independently recorded SHA-256 for your trusted
local CLI. Use a trusted, stable executable path: the digest checks the bytes
read before launch, not whether an adversary replaces the file afterward.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The checker verifies the binary pin before launching, freezes the formula
pair, then prepares the synthetic cases in an owned temporary directory. It
checks both complete output windows and seven refusal cases, including a
missing oracle and a final symlink to an otherwise valid oracle. The full check
requires a symlink-capable temporary filesystem. On Windows, creating the
test link may require Developer Mode or symlink privileges. If a link cannot
be created, the checker fails rather than skipping the test.

To run your own reviewed replay, first use `freeze-draft-shortlist --profile v1`
with exactly one incumbent and one candidate. Supply the same reviewed files:

```sh
atomloom replay-frozen-draft-windows --profile v1 \
  --frozen FROZEN_JSON FROZEN_RAW_SHA \
  --contract CONTRACT_JSON CONTRACT_RAW_SHA \
  --windows WINDOW_MANIFEST_JSON WINDOWS_RAW_SHA \
  --cases ORACLE_JSON ORACLE_RAW_SHA \
  --incumbent INCUMBENT_SOURCE INCUMBENT_RAW_SHA INCUMBENT_PLAN_SHA \
  --candidate CANDIDATE_SOURCE CANDIDATE_RAW_SHA CANDIDATE_PLAN_SHA
```

Every SHA is a lowercase 64-digit SHA-256. Raw pins identify the exact file
bytes; plan pins identify compiled formulas and are not interchangeable with
raw pins. The historical manifest declares ordered windows, a signed-integer
evaluation cutoff, each case ID and family, and feature, decision, and label
availability. The oracle contains ordered `{case_id,input,expected}` records.
The manifest, frozen roster, and every case are checked before formula steps
run. The command verifies supplied metadata and equality against the supplied
oracle, not whether data was unseen, independent, future-free, or representative.

Use a caller-owned trusted local directory with ordinary regular files.
Final symlinks and missing files are refused; this is not a filesystem
sandbox, cannot identify network mounts, and does not police parent paths.
There is no HTTP or provider API, network client, or automatic execution.
