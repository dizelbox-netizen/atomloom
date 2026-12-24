# Spatial research laboratory

Synthetic measurements from three planar stations: per-station local
Moran scores, Geary contrast, binary adjacency joins, quadrat count
dispersion, translation-corrected K, inverse-square interpolation,
finite Mantel label permutations and directional semivariogram.

The formula exposes exact structured inputs and outputs. It is editable
in either source form. The independent Python checker uses explicit
adjacency matrices, rational cell membership, shifted rectangle intersection,
common-product interpolation weights, direct matrix label permutations and
a dot-product squared cone identity (not the implementation's cross test).
Both formula stdout byte streams must agree and typed JSON equals the
independent results.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 89 case oracles and the eight-operation fixture.
Native dual-DSL and focused Go execution, including 11 refusals, remain pending.
