# Exact piecewise linear reference formulas

```loom
loom 1;
formula interpolate;
input knots: records;
input queries: records;
let result=records.evaluate_keyed_linear_curves_int@1.0.0(knots=$inputs.knots,queries=$inputs.queries);
output result=$steps.result;
```

For knots [{key:"a",x:0,y:0},{key:"a",x:3,y:2}] and query {key:"a",x:1}, output exact 2/3, not a float. Supply valid JSON input; edit the formula, compile-text to JSON, inspect and run either DSL. `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA` evaluates 150 independent synthetic exact cases and six refusals in both forms. No external data or claims.
