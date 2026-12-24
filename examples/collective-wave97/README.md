# Editable collective decision laboratory
Fictional preference and resource allocation models. Twelve visible steps compare ranked-pair locking, supplied-axis consistency, finite row sensitivity, grade aggregation, proportional committee, seat allocation, matching stability and mathematical envy/Nash objectives. The matching result feeds the audit through a real typed getter. No real voting, hiring, policy, compliance or decisions.
After native verification:
```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py --oracle-only
```
Actual independent oracle-only 104 positive references and fixture passed; native pending. [Full contracts](../../docs/collective-wave97.md).
