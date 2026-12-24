# Finite workflow conformance Lab

Open formula.loom or formula.json in Workspace, Inspect eleven visible
steps, supply input.json and explicitly Preview. Synthetic traces and
a declared split/join model demonstrate weighted direct-follow counts,
candidate places, token replay, alignment, finite soundness evidence,
prefix escaping transitions, shuffle closure, DFA hiding, ID-level order
counts, independence diamonds and exact finite observation mass.
No real activity, external source or causal/quality inference is claimed.

Run python3 check.py --oracle-only for the independent finite references.
After integration python3 check.py /path/to/atomloom verifies both
representations, 114 positives and 20 refusals. Native verification
has not run on this source-only draft.
