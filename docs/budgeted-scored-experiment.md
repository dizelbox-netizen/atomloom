# Budgeted scored experiments

A separate deterministic Lab profile; not the legacy scored or benchmark wire.
The caller supplies the existing scored-experiment spec (exact candidate and
scorer contract, validation and holdout SHA-256, cutoff and score floors),
and two explicit, inclusive, nonnegative counter ceilings.

## What is measured and when

Each candidate executes on every validation case once under the existing
draft execution limits; the scorer executes separately. Counters add native
handler calls, charged logical steps and charged serialized output bytes over
the complete successful candidate workload only. They exclude scorer work,
other candidates, actual CPU time, memory, cost, and network. All counter
ceilings are post-execution eligibility checks, **not hard runtime quotas**.
Over-budget candidates execute before being rejected by the comparison.
A failed candidate has no comparable counter total (its attempted work did
occur). These totals cannot estimate the cost of the complete Lab search.
Actual protective runtime limits remain those of the existing draft gate
and per-case executor. The pure gate relies on registered handler descriptors;
it is not an OS resource sandbox or a verifier of handler honesty. Counters
are engine charges only. Caps are checked independently; no saturation.

A candidate needs every case scored, the exact mean-score floor and all three
counter ceilings. Pareto dominance maximizes score and minimizes each counter.
One nondominated candidate freezes; zero candidates or multiple tied/tradeoff
candidates abstain, publish no artifact. Exact duplicate compiled plan
identities conflict before dispatch; the formula hash includes the name. A
renamed but behaviorally identical formula can remain distinct and may tie
or dominate. This is not semantic
equivalence detection and the result is not an approval or promotion.

## Holdout trust boundary

Selection receives validation bytes only. The caller must obtain a separately
authored holdout, commit to its exact bytes before selection, and independently
retain the emitted artifact digest from the trusted validation stage before
accessing holdout data. Verification accepts only that artifact digest and its
pinned holdout and evaluates the frozen winner, never a runner-up. It rejects
ID, exact normalized input, family and cutoff overlap through the existing
split check. These checks cannot prove that cases are independently authored,
that no semantic overlap exists or that the caller did not inspect holdout
data. A caller who alters a structurally consistent artifact and recomputes
the digest may open the new bytes. A pin is an equality check and caller-trust
boundary, not a signature, access log or anti-peeking proof.

Verification reports the already frozen candidate's score and comparable
counters on the held-out split against the independently declared floors
and ceilings. Failed or over-budget holdout yields not_passed, never
reselection. No raw case outputs or values in reports; source documents
remain part of the frozen artifact, as in existing scored experiments.
Excluded case ID, family and typed input fingerprints are unsalted SHA-256
and can permit guessing low-entropy values or correlating records. They are
not anonymization or a privacy guarantee; restrict artifact access.

The implementation includes unit tests for post-execution ceilings, excluded scorer
and competitor work, exact canonical identity versus behavioral equivalence,
trusted-pin alteration rejection and the consistent-repin limitation. The focused
native Lab and CLI tests passed on the local synthetic fixtures. An independent
executable maintenance oracle obtained validation scores 38 and 31 with 74 and 78
charged output bytes respectively (four calls and steps each); the frozen winner
scored 29 on a separately pinned synthetic holdout and did not pass the floor of
32. These observations demonstrate the profile, not production-data validity.
