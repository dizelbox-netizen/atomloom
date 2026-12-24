# Sampled-state monitoring research

Open the editable, stock-atom formula and ready synthetic input at
[examples/sampled-state-monitoring-research](../examples/sampled-state-monitoring-research/README.md).
This laboratory combines temporal evidence and reusable records/logic atoms to
produce one structured JSON monitoring review. It is useful for retrospective
registry observations, service poll evidence and analogous research; it does
not itself acquire, authenticate or mutate external records.

The complete workflow produces three complementary views:
1. What actually changed between sampled observations, and how observations
   with an identical recorded label form consecutive sampled runs.
2. Which intervals exceed an explicit sampling-gap tolerance, which requested
   windows have no samples, and the counts of each.
3. Which requested cutoff ticks have an exact observation, and which need
   review because only adjacent observations (or none) exist.

It deliberately makes no unobserved-state, availability, sold/removed, outage,
continuous-run or causal claims. The exact observation list is the appropriate
input for a later decision with a strict cutoff, but is not an authorization
to execute actions. The general review list can contain observations beyond
the cutoff and is retrospective only.

Independent Python oracle: 24 exact fixtures (including empty, clean, signed
extremes and fixed-seed irregular sample histories), and 16 whole-refusal
cases. Native checker compares authored and portable formula structures,
exact JSON results in both forms, and zero stdout on refusal.
