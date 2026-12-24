# Synthetic evidence review audit

Original fictional example; no real books, quotations, bibliographies,
ranking accounts, evidence text or external sources. URLs use the inert
example.invalid domain. Nothing is fetched. A reviewed_excerpt label means
the caller supplied that label; this lab did not read or verify an excerpt.
This is a review workflow, not a corpus study, truth checker, endorsement
or independence verification.

After native validation, run manually:

    atomloom run formula.json --input input.json
    atomloom run-text formula.loom --input input.json

Both formats expose the same transparent atom graph. Inspect before choosing
Preview explicitly in Studio. The standalone lab draft omitted managed
Studio registration. When the managed gallery includes this lab, opening
loads editable source and inputs only; there is no automatic run.

Inputs: claims (unique claim_id and invented question), discovery (unique
signal_id, claim_id, work_id, URL, discovery_kind, rank), and evidence
(unique record_id, claim_id, work_id, evidence_family, URL, locator,
access_grade, relation, independence_label, role). Exact fictional ID,
URL and locator syntax is visible in the formula, not an identity resolver.
Discovery rows are separately counted by work and URL, with unresolved
identities and orphan claim IDs exposed. Rank is never evidence.
Missing/unknown/malformed non-key evidence fields are unqualified unless
the row satisfies the explicit reviewed-contradiction conditions.
The three unique_by identity-key checks accept homogeneous int64 or string
keys (including empty or unpatterned strings); missing, null, boolean,
mixed-type or duplicate keys refuse the run. These checks are not identity
syntax validation. The fixture uses strings, and subsequent joins and
counting operations have their own typed key contracts. All unclassified known evidence
is output for human review.

Qualified support requires source_evidence role, reviewed_excerpt access
grade, well-formed supplied work ID, fictional URL, section locator,
supports relation, declared_independent label and well-formed supplied
family ID. A reviewed contradiction needs those reviewed source fields
and contradicts relation, without requiring an independence label.

The gate needs >=2 distinct qualifying work IDs AND >=2 distinct
caller-labeled evidence families, no unqualified evidence for the claim,
no reviewed contradiction and no identity-label conflict. Work IDs mapping
to multiple qualifying family labels and URLs mapping to multiple
qualifying work IDs are flagged conservatively across the supplied corpus.
URLs are counted separately, never evidence of independence. Orphan rows
are exposed separately rather than attributed to listed claims. Claims
not meeting all requirements remain needs_evidence_review. The gate merely
lists ready_for_human_review: supplied labels and locators may be false
or incomplete. No proof of truth, actual access, bibliographic identity,
causal support, independence, significance or generalization.

The editable graph uses 41 low-level existing pure atom steps.
Exact expected output is expected.json. Claim-1 is the only ready claim:
two URLs for work-A1 count as one work; work-B1 and its separately labeled
family satisfy thresholds. Claim-2 has discovery signals only, claim-3
two works in one family, claim-4 an unknown row, claim-5 a reviewed
contradiction, claim-6 conflicting family labels, and claim-7 the same
URL mapped to two works. Every claim and evidence row is invented.
The distinct work, URL and family counts are separate visible outputs.

check.py is an independent direct per-claim oracle. Eight synthetic
scenarios include rank perturbation, absence of discovery/evidence,
repeated work URLs and changes to supplied blockers. Counterfactual
scenario changes are tests, not instructions to delete evidence.
Native gate (pending) checks both DSLs and 15 whole refusals: duplicate,
missing, null, boolean and mixed-type identity keys, for each of the three
input record groups. The Python reference is intentionally restricted to
the fixture string-ID domain; it does not model all valid int64-key inputs. Source-only verification does not validate native execution.
