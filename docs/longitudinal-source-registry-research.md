# Longitudinal multi-source evidence review
Open [the editable workspace and saved fixture](../examples/longitudinal-source-registry-research/README.md).
Unlike the two-snapshot market registry and the one-stream sampled-state
monitor, this laboratory examines pairwise temporal agreement across multiple
sources and unequal observation schedules. It separates same-tick joint
agreement/disagreement from unilateral reports, projects consecutive sampled
conflicts and observed reversals, and exposes matching-direction transition
brackets without inferring causality or identity. Single-source entities are
retained explicitly as unresolved, not dropped during pair generation.

A structured output includes the underlying evidence, distinct unpaired
entities, counts and deterministic review flag. It is a retrospective evidence
tool, not an authority to remove or update records. All sample inputs are
synthetic and no live service is invoked.

Native proof checker compares the authored and portable structures and both
native DSL forms against an independent Python oracle (28 exact scenarios,
9 whole refusals). The ready-to-import workspace contains exact formula and
input text. The expected result for the default fixture is saved alongside it.
