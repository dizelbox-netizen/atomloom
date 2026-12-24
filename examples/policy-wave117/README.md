# Editable synthetic decision/evidence laboratory

Open formula.loom or formula.json with input.json in Workspace and explicitly Preview. Edit hypothetical case vectors, rule list, priority ties, declared evidence, resource caps and intervals. All eleven steps are pure finite model inspections only; no actual authorization, automated approval, credentials or policy changes.

Baseline: shadowed rule2 has earlier cover [0,1]; one decision difference and one ambiguous priority case; equivalent subset [0,1]; reject-only conservative model picks override0 cost2; subject a declared capability conflict; 2 of 3 reviewer slots match; pinned approval active at tick2, revoked by3; budget spent[3,2] after expiry; delegation ancestor violation also reported for descendant; incomplete and contradictory obligations distinguished. Compare expected.json.

Run `python3 -B check.py --oracle-only` for independent references; native dual DSL verifier expects explicit CLI and verified SHA-256. Source-only draft, no native result claim. See docs/policy-wave117.md.
