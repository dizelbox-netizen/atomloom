# Editable experimental-design laboratory
Synthetic runs/response values and declared models. Twelve visible typed steps produce regular factorial runs, foldover deconfounding, omitted-term bias, finite G-optimal design, GLS, leave-group-out refits, quadratic stationary point, algebraic Fieller ratio set, effective degrees of freedom, adjusted block contrasts and hysteresis areas. Constructed runs feed the foldover step through a typed getter. No actual experiment, significance or physical certification.
After native validation:
```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py --oracle-only
```
Independent oracle-only103 positive references and fixture passed; native pending. [Contracts](../../docs/experiment-wave103.md).
