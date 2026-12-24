# Editable synthetic accounting/reconciliation lab

Open formula.loom or formula.json with input.json in Workspace and explicitly Preview. Edit hypothetical journals, dated invoices, supplied currency/discount/tax ratios, receipt/sale lots and recognition period records. Eleven pure arithmetic models, never actual accounting entries or payments.

Baseline: USD journal balanced but EUR entry difference2; partial reversal residual4; first payment unapplied2; statement matching two optimum assignments; USD aging buckets0,7,3,0; rounded line vs aggregate gross13 vs12; FIFO COGS16 versus exact weighted-average248/15; two settlement differences cancel; accrual middle period unobserved (null, no total comparison); purchase evidence has price and currency mismatch. Compare expected.json.

Run `python3 -B check.py --oracle-only` for independent synthetic references; native dual DSL checker requires explicit CLI and verified SHA-256. Source-only draft, no native result claim. See docs/ledger-wave119.md.
