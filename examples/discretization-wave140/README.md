# Scalar field numerical discretization lab

Two fictional square meshes use alternative diagonals. Inspect explicit vertices, triangles and rational coefficients, modify named inputs and explicitly preview the pure eleven-step formula. Outputs: exact assembled stiffness/mass/load, affine lifting, flux jump, conforming refinement and parent IDs, full/partial coverage, nonuniform balance, minimum-energy oriented flows, Jacobian signs, gradient discrepancy, prolongation rows and level segments. No physical forecast/safety judgment.

The JSON and Loom formulas are equivalent declarations. The exact stored expected output is independently computed. Run python3 check.py --oracle-only without native binary, or provide the reviewed CLI as sole checker argument for actual dual-format verification. No external data/media or device input.
