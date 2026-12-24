# Synthetic resource calendar and scheduling lab

Inspect or edit formula.loom and structured input.json, then choose an
explicit pure run. The hypothetical calendar has a gap: required jobs
cannot fit its base capacity. Buying abstract capacity is only a modeled
cost, never a purchase or live scheduling action.

    atomloom run-text examples/planning-wave105/formula.loom --input examples/planning-wave105/input.json
    atomloom run examples/planning-wave105/formula.json --input examples/planning-wave105/input.json
    python3 examples/planning-wave105/check.py --oracle-only

Independent expected results: zero base schedules; overtime cost6 with
starts [0,2,2]; deliberate idle yields earliness/tardiness cost0;
open-shop makespan3; blocking-flow makespan9; worst scenario regret4;
family batch completion7; two periodic phase assignments; replanning
cost2; conflict tasks [0,1]; interrupted slot allocation cost10.
The Python oracle enumerates actual start vectors, permutations,
integer occupied slots, discrete blocking transfer ticks, batch partitions
and complete tiny timelines. 110 generated positive references, eleven
native refusal cases are included. For dual DSL native comparison pass
locally built CLI path and independently recorded SHA-256 instead of
--oracle-only. Source-only preparation does not prove native execution.
See docs/planning-wave105.md for exact bounds and assumptions.
