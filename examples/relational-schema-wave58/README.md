# Relational schema laboratory

The editable formula and exact input examine a synthetic order/item/customer
schema. Order determines customer, customer determines city, and item
determines price. The candidate key is order+item. The input relation fails
2NF/3NF/BCNF, while the supplied normal-form decomposition is lossless and
preserves the declared dependencies. It also compares a separate finite
three-bit parity relation: its multivalued and three-way join dependencies fail,
with four missing/spurious tuples. No real databases or external actions.

Both formula forms return the same structured `expected.json`. Run the
independent checker using a reviewed native CLI; it also tests small symbolic
FD systems against direct set/tableau oracles and finite joins against a
Cartesian-product oracle.

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

The checker compares the two CLI stdout byte streams and uses type-exact
recursive JSON comparisons (boolean, integer, null and other scalar types
are distinct). Planned native coverage: 126 independently checked dual-DSL
cases, seven whole refusals, and the nine-operation fixture. Native execution
is pending for this source draft. The independent fixture/property and
scalar-collision oracle can be checked without a CLI:

```sh
python3 -B check.py --oracle-only
```
