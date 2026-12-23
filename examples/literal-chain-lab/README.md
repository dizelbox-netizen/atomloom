# Generate editable typed literal-chain candidates

A fictional record has two string fields, `reading` and `other`. The target
contract is one object `value` in, one int64 `result` out. The caller
allowlists the exact versions of `object.get_string`, `object.get_int64` and
`integer.parse_decimal`, and explicitly supplies the two possible field-name
literals. The bounded generator emits four canonical candidate documents,
without opening any examples or executing any handler.

```sh
atomloom literal-chain-candidates goal.json --expect-goal <SHA256_OF_EXACT_GOAL_BYTES>
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 <TRUSTED_CLI_SHA256>
```

Each candidate includes the exact canonical formula JSON string, formula
SHA-256 and native plan SHA-256. Write the string's UTF-8 bytes unchanged
to a local file to use the existing `experiment-select` command. The checker
demonstrates that separate step, with two synthetic validation cases
and an independently pinned, disjoint two-case holdout passed to the
existing `experiment-verify` command. Explicit `run` then confirms exact
signed MinInt64 and MaxInt64 output for the candidate selected on the
supplied validation data. This is a narrow synthetic example, not evidence
of generalization, future accuracy, performance improvement, or profit.

Two same-length getter/parse plans also tie on equal fields (2/2 each),
irrespective of candidate argument order; the selector abstains and creates
no artifact. With two additional labeled contrast records, the candidates
score 4/4 versus 2/4. The checker verifies the selected synthetic formula
against a separately pinned, untouched MaxInt64/MinInt64 pair. This is
only a demonstration of discriminating hypotheses using explicit labels.
