# Ideal finite quantum algebra lab
A synthetic circuit creates a two-qubit Bell state. Visible formula steps compute exact marginals, Pauli expectations, reduced density, Schmidt rank and fidelity; stabilizer syndrome feeds a minimum-weight Pauli witness. Other branches analyze a small CSS code and conjugated Pauli. Twelve editable steps, eleven structured outputs. No hardware or real-world inference.
After native validation:
```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py --oracle-only
```
Independent oracle-only 162 positive references and exact fixture passed; native pending. [Contracts](../../docs/quantum-wave95.md).
