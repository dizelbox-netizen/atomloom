# Exact spatial CAD analysis lab

Open one of the two editable formula files and structured input JSON in
Studio. Inspect the eleven pure atoms and explicitly Preview edits. The
synthetic plane intersection occurs at t=1/4, coplanar triangle overlap is
a segment, closest triangle distance squared is 3, and skew segment squared
distance is 1. Two overlapping 2×2×2 boxes have exact union volume 15; the
sample tetrahedron volume is 4/3 and plane section area squared 3/4. The
enclosing sphere center is [2/3,2/3,2/3] with radius squared 8/3. A 3×3×3
voxel shell has 54 exterior faces and one single-cell cavity with 6 faces.
All results are finite general-purpose mathematical diagnostics only.

Run `python3 check.py --oracle-only` for the independent reference, or
supply a reviewed AtomLoom CLI path and exact SHA-256 to perform the
dual-DSL native checks. See `docs/spatial-cad-wave100.md` for contracts.
