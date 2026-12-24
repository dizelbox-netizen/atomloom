# Offline paired alert-score robustness study

The example at examples/paired-alert-decision-lab composes 20 existing pure atom steps and 14 structured outputs. It starts from a single held-out cohort table rather than matching unrelated predictions by row order. A duplicate ID is refused, score/outcome projections retain identical paired observations, and different score metric families consume explicitly named actual/event ports.

This study intentionally separates ranking, error quality, rank ties, low-false-positive performance, and threshold-dependent utility. Two synthetic threshold conditions illustrate a material preference reversal in the same holdout, while a swapped-score cohort and all-tied score cohort verify sensitivity rather than memorized results.

All contracts, exact sample results, and runnable commands are in the example README. It is offline capability demonstration only: no model deployment, data collection, live inference, real operational decisions, profitability or significance claims. It neither proves an unbiased holdout nor chooses a winner automatically.
