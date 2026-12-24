# Scientific numeric-raster laboratory

Open/edit formula.loom or equivalent formula.json. All inputs are tiny synthetic integer grids, not image files. Steps expose exact resampling, directional projections, grayscale segmentation, texture, topology and reversible CDF 5/3 lifting. The forward coefficients explicitly feed inverse through a typed getter.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` checks independent references and fixture, not native implementation. See docs/raster-science-wave75.md for limits.
