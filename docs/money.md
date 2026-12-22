# Exact amounts, reconciliation and allocation

The built-in `money` type is an object with precisely two fields:
`{"currency":"USD","minor":105}`. The currency field is a three-letter
uppercase identifier; AtomLoom does not consult an ISO catalog or infer
decimal scales. The caller decides what one minor unit means. These pure
`1.0.0` atoms perform integer arithmetic; they don't fetch prices, convert
currencies, authorize payments, or write a ledger.

| Atom | Contract |
| --- | --- |
| `money.add`, `money.subtract` | `left: money, right: money → money`. The identifiers must match. |
| `money.compare` | Same arguments; returns the integer −1, 0 or 1. Rejects different currency identifiers. |
| `money.multiply` | `amount: money, factor: int64 → money`. Exact signed multiplication. |
| `money.sum` | `amounts: array, currency: string → money`. Every entry must be money with this same currency. Empty input returns zero in that currency. |
| `money.totals_by_currency` | `amounts: array → records`. Return one money-shaped record per identifier in alphabetical order. Never combine currencies. |
| `money.scale` | `amount: money, numerator: int64, denominator: int64, rounding: string → money`. Divide exactly before rounding; denominator must be positive. Supported rules: `toward_zero`, `half_away`, `half_even`. |
| `money.allocate` | `amount: money, weights: array → records`. Return one money-shaped record per weight in the original order; see the allocation rule below. |

Any arithmetic result outside signed int64 is rejected.
Products and sums use exact intermediate arithmetic: an intermediate
value exceeding int64 is not itself a failure if the final value fits.
`sum` and `totals_by_currency` accept at most 16,384 entries.

Scale rounds once to an integer minor unit. `toward_zero` truncates.
`half_away` rounds to nearest and away from zero on a tie. `half_even`
rounds to nearest and chooses an even integer on a tie: 2.5 becomes 2,
3.5 becomes 4, and −2.5 becomes −2.

Allocation accepts 1–4,096 nonnegative integer weights and at least one
positive weight. Divide the magnitude of the total by the sum of weights
proportionally, keeping each whole part. Give leftover units to the
largest fractional remainders; ties go to earlier input positions. Restore
the original sign after assigning all units. Zero weights stay zero and
the shares sum exactly to the original amount, even for refunds.

## Synthetic reconciliation example

```sh
go run ./cmd/atomloom run examples/money-reconciliation/flow.loom.json --input examples/money-reconciliation/input.json
go run ./examples money-reconciliation
```

The sample uses an illustrative order total of 877 minor units, a rounded
discount of 110, and an adjusted amount of 767. Three equal shares are
256, 256 and 255. The difference against the recorded 760 is 7, while a
separate ledger keeps EUR and USD totals distinct.
