# Spectral and iterative matrix lab

Edit the structured integer input JSON and the JSON or text formula. The 11 independent branches expose the real typed contracts and exact outputs. In the starter fixture:

- pivoted PLU swaps rows; minimal polynomial is (x−1)^2;
- Jordan census has one size-2 block at λ=1 and one size-1 block at λ=2;
- Drazin index 1, inverse [[0,1/4],[0,1/2]]; two exact spectral projectors;
- conjugate gradient solves the symmetric positive-definite system in two steps, x=[1/11,7/11]; sequential SOR has residual squared 49/20736 after two sweeps, not solved;
- two exact Lanczos vectors with breakdown; separated Gershgorin components [0,4] (two eigenvalues) and [10,10] (one);
- nilpotent exponential contains 1/2 in the top-right entry; Schur complement 5/2 with determinant product 5.

With the stock binary built from containing source:
```sh
atomloom run examples/spectral-wave84/formula.json --input examples/spectral-wave84/input.json
atomloom run-text examples/spectral-wave84/formula.loom --input examples/spectral-wave84/input.json
python3 examples/spectral-wave84/check.py /absolute/path/to/atomloom <sha256>
```
Use Studio to inspect each branch and structured output. All operations are pure, bounded and exact; no real system or external service is accessed. See [contracts](../../docs/spectral-wave84.md).
