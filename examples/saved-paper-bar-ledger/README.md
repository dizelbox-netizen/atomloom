# Paper-only saved-bar ledger (illustrative strategy, not investment advice)

This is an executable, editable AtomLoom **bundle** with a local pure SCAN
reducer. The reducer and entry are both defined in the same source document;
all arithmetic, eligibility, capital checks and state changes are visible
stock atoms. There is no strategy-specific hidden Go operation, LLM, broker,
network, database, account, order, or live market data.

## Run or inspect

From the repository root, using a built AtomLoom CLI:

```sh
atomloom compile-text examples/saved-paper-bar-ledger/flow.loom
atomloom run-text examples/saved-paper-bar-ledger/flow.loom --input examples/saved-paper-bar-ledger/input.json
atomloom run examples/saved-paper-bar-ledger/flow.loom.json --input examples/saved-paper-bar-ledger/input.json
python3 examples/saved-paper-bar-ledger/check.py /path/to/atomloom <exact-binary-sha256>
```

Open `flow.loom` (text) or the equivalent `flow.loom.json` (compiled portable
bundle) in Studio, inspect the entry and included local.paper_bar definition,
edit the rule and input data, and explicitly run/preview as desired. The
supplied input is entirely synthetic, with both negative prices and signed
timestamps to exercise exact integer handling. No real stock symbols or
observations are present. In Studio, search Gallery for `saved-paper-bar-ledger` and explicitly load the synthetic fixture, or import the Workspace file.

## Contract and assumptions

Input JSON contains:

* `bars`: 0..64 ordered records with exactly `start,end,open,high,low,close`,
  all signed int64. Half-open intervals `[start,end)`, nonempty, strictly
  nonoverlapping; gaps allowed; no sorting or gap fabrication. Prices are
  signed common integer tick units, bounded by ±1 trillion, low/high
  enclose both open and close.
* `initial_wealth`, `entry_cost`, `exit_cost`: nonnegative signed int64
  common tick units, each ≤1 trillion. No percentage fee approximation.

Rule: after observing a completed bar, record whether its close strictly
exceeds its open. The next bar is eligible only if its start exactly equals
the previous end. Only in that eligible next bar, if the **prior** bullish
signal was true, model a **one-unit** long at the observed opening price and
close out at the observed closing price. No first-bar/gap fills, no position
carried across the bar, no shorting, no borrowing or implicit liquidation,
no trade while signal is false. A gap bar's close can become the next
contiguous bar's observation. The current close cannot determine its own
entry; it is used for settlement and the *next* signal.

Before each proposed trade, require modeled wealth ≥ max(open,0) + entry
cost + exit cost (both fees reserved). An unfunded proposal **refuses the
whole run**, rather than synthesizing a fill, skipping the trade, or silently
borrowing. The reserve for negative prices is a deliberately simple paper
rule, not a margin model. Large signed losses may produce negative modeled
wealth; that is recorded, and any later unfunded proposal refuses. Bounds
keep all checked integer arithmetic away from int64 overflow; malformed
settings or bars refuse without publishing a partial ledger.

Gross change = units × (close−open); charged cost = units × (entry+exit);
net change = gross−cost; wealth is cumulative net change from starting
wealth. Peak includes starting wealth; drawdown = peak−wealth; maximum
drawdown is the running maximum absolute tick loss from peak. No compound
returns or annualization.

## Outputs

`initial_state` and `ledger` (one SCAN state after each closed bar). Each
ledger entry includes exact original bar, prior decision signal, eligibility,
reason, unit count during the bar (0 or1), position_before/after (always0),
capital_required, gross_delta, cost, net_delta, wealth, peak, drawdown,
max_drawdown, and updated state for next observation. `prior_signal` in the
resulting state means signal available **for the next row**; `decision_signal`
is the signal considered for this row.

The supplied six-bar fixture yields wealth in ticks
1000 → 1005 → 996 → 996 → 996 → 997 (initial 1000, then one value per
bar), with three modeled trades and max drawdown9. This is a synthetic
test result, not a profit prediction, optimized strategy, or evidence of
market profitability. The model assumes exact opens/closes, no liquidity,
spread, latency, slippage, corporate-action, tax, margin, or exchange
calendar inference beyond supplied intervals and explicit fixed costs.
Real historical bars and independently frozen train/validation/holdout
evidence would be needed before any investment conclusion.

The independent Python checker verifies exact native text and JSON outputs
for empty, gap, signed extreme timestamps and prices, 64-bar boundary,
negative wealth, deterministic randomized cases, prefix causality, and
whole refusals (shape, OHLC, overlap, type, cap, capital, late invalid).
