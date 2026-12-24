# Editable synthetic astronomical data-analysis lab

Open formula.loom or formula.json with input.json in Workspace and explicitly Preview. Eleven visible pure saved-observation calculations. Edit weighted light curve and declared period, synthetic transit candidate, exposure windows, pixel masks and calibration arrays, saved offsets, catalogue vectors and spectra. No actual astronomy data fetched and no telescope/vehicle actions or discovery claim.

Baseline: negative tick folds to phase3/4; training candidate depth8, heldout frozen-model improvement24 (not detection); declared modeled exposure coverage3/4; aperture observed net16, independent variance13/3 with one source pixel missing; annulus clipped median7/2; calibrated first pixel32; difference overlap4 but measured3; angular ranking same,tilt,right,opposite; signed equivalent width7/10; weighted centroid37/3 shift1/36; coadd mean5/2 and variance3/4. Compare expected.json.

Run `python3 -B check.py --oracle-only` for independent synthetic references; native dual DSL checker requires explicit CLI binary and verified SHA-256. Source-only draft, no native result claim. See docs/astronomy-wave120.md.
