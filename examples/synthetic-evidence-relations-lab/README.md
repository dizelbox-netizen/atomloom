# Saved citation and declared relation evidence research

This manual Workspace lab audits a fictional collection of tokenized
documents, caller-labeled requirements and explicitly declared triples.
It does not read real books, discover sources, identify people, infer
truth, interpret language, authenticate authorship or establish causality.
No source fetch, model call, storage mutation or external action.

Open either editable formula and `input.json` in Studio. Inspect the
17 visible typed steps and 12 output ports; then choose Preview manually.
No Gallery registration or automatic run is included.

## Follow the evidence, rather than a prose conclusion

1. The token citation audit checks the exact saved offsets. A and its
   copy, B, C, G and H verify. D has a unique relocation suggestion,
   E multiple possible locations, F no saved document. No citation is
   silently corrected. Only exact verified rows are admitted.
2. Caller annotations join the verified citation ID **and** document.
   The formula retains held annotations and separately reports coverage
   from all declarations versus verified-citation-only annotations.
   Even a verified quote does not validate the human support label.
3. A and A-copy belong to the same declared family; they count as one
   support family for first-link. B declares contradiction. C explicitly
   declares unknown for countercheck; omission is not false. Verified
   second-link support comes from G and H, not held D,E,F.
   Countercheck lacks support and the claim has contradiction.
   Declared families are not proof of source independence.
4. Explicit fact links match verified support annotations by citation ID,
   document, claim and requirement. A, G and H are admitted; D and B are
   excluded and listed separately. This linkage is caller-declared, not
   entailment or factual extraction. Projecting the admitted rows gives
   the exact ordered base triple list, so relation proof ordinals can
   be mapped back to their original admitted citation/fact link.
5. In a deliberately artificial relation model, alpha→beta and
   beta→gamma edges compose to alpha→gamma path. A third declared
   fact directly asserts the same path. Minimal base supports are
   [2] and [0,1]; the closure's first proof is the initial direct fact,
   not a complete proof enumeration. The toy policy intentionally lists
   that path as forbidden to demonstrate inconsistency. The deletion
   minimal core is [2]; minimum deletion suggestion is [0,2], retaining
   [1]. This is not a claim that the removed assertions are false and
   does not apply the repair.

The formula audits the projected declared annotation shape, including
the held annotations, for family/claim validity. Fact links failing the
explicit gate remain held; their excluded triple values are not
schema-validated by the later admitted relation operators. Inputs are
bounded by the actual stock atom contracts. Results apply only to these
saved declared rows, not to information missing from the corpus.

## Verification

The independent Python reference performs direct token searches, per-family
sets, explicit citation matching, bounded rule closure, and exhaustive
base-subset support/repair checks. The exact expected object passed all
12 outputs and six adverse cases: duplicate document, duplicate citation,
inconsistent document-family declaration, unknown requirement, duplicate
admitted triple and invalid rule. Native execution remains pending.

```sh
python3 examples/synthetic-evidence-relations-lab/check.py --oracle-only
atomloom run-text examples/synthetic-evidence-relations-lab/formula.loom --input examples/synthetic-evidence-relations-lab/input.json
atomloom run examples/synthetic-evidence-relations-lab/formula.json --input examples/synthetic-evidence-relations-lab/input.json
python3 examples/synthetic-evidence-relations-lab/check.py /absolute/path/to/atomloom <exact-sha256>
```

The last command checks both DSL forms against the independent expected
object and checks whole refusal without partial output on all six adverse
inputs. See [corpus contracts](../../docs/corpus-wave109.md) and
[declared relation contracts](../../docs/knowledge-wave110.md).
