# Exact geometry diagnostic lab

Open/edit formula.loom or equivalent formula.json. Inputs are synthetic Cartesian geometry and triangle faces; no real physical control or external data. Different steps expose triangulation, enclosing circle, Minkowski hull, Voronoi polygons, saved-path closest approach and mesh topology. Orientation output is explicitly fed into algebraic volume computation.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
Reference-only: `python3 check.py --oracle-only`. It does not run native operations. See docs/geometry-wave69.md for limits.
