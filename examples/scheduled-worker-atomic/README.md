# Atomic scheduled Worker admission

This offline example binds two reviewed pure formulas. The schedule produces an object
containing exact Worker inputs. A successful slot and its queued Worker job commit
in **one** local Store.Update, not two separate stores.

Run `python3 examples/scheduled-worker-atomic/check.py /absolute/path/to/atomloom`.
It uses fresh stock CLI processes and the fixed Worker child, with a private temporary
store. The saved result is independently checked against signed MaxInt64; repeating
the scheduler tick or queue run does not create a second job. Completion stdout is
discarded deliberately, then read using the persisted plan and task pins.

The companion Go test kills its owned subprocess before an actual FileStore commit
and after a commit before reply. It reopens the same store and runs a distinct Worker
process. These are local trusted pure fixtures, not remote worker attestation, hosted
triggers or exactly-once external effects.
