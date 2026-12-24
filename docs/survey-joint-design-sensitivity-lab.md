# Survey joint-inclusion design sensitivity lab

[Open the editable lab and four Studio workspaces](../examples/survey-joint-design-sensitivity-lab/README.md).

A finite-population total estimate can remain exactly the same under
different joint-inclusion assumptions even when the design variance estimate
changes substantially. This bounded teaching example studies two observed
units. It uses a single set of measured values and marginal inclusion
probabilities, two supplied joint-probability matrices and an
independent-inclusion variance benchmark. It does not generate a sampling
design, estimate its probabilities, or assert globally feasible inclusion
probabilities from merely local pairwise bounds.

Each sampled unit record contains signed integer measured value,
strictly positive first-order inclusion probability numerator, and an
explicit common positive integer probability denominator. The formula checks
record count, denominator agreement, and the diagonals of both supplied
joint matrices against the sample's first-order numerators, then invokes
`metrics.horvitz_thompson_total_variance_int` for each matrix. That
atom validates its bounded symmetric positive joint matrix and pairwise
Fréchet bounds. The independent `metrics.poisson_sampling_total_variance_int`
atom computes the corresponding independent-inclusion benchmark from the
same sample records. Generic exact object equality, boolean logic and
record projections report agreement or differences without rounding.
A negative estimated variance is preserved and flagged, never square-rooted
or silently clipped.

The variance estimates describe what the supplied design assumptions imply
for this realized synthetic sample, not known population variance, empirical
precision, a confidence interval, valid standard error, statistical
significance, nor a recommendation to select the smallest variance estimate.
A real analysis needs a known population frame, inclusion design and
valid first/second-order probabilities, with appropriate coverage and
uncertainty methods. Here the same two sampled units and margins are fixed
deliberately so the effect of changing only the joint inclusion weights
is visible. No external source or model is invoked.
