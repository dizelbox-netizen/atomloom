# Exact labeled sparse integer matrices

Six editable formulas and independent dense arithmetic oracles are in
`check.py`; run `python3 check.py /path/to/atomloom --expected-cli-sha256 SHA256`.

```loom
loom 1;
formula sparse_product;
input left:object;
input right:object;
let result=records.multiply_labeled_sparse_matrices_int@1.0.0(left=$inputs.left,right=$inputs.right);
output result=$steps.result;
```

Input `{"left":{"rows":["a"],"columns":["inner"],"cells":[{"row":0,"column":0,"value":"2"}]},"right":{"rows":["inner"],"columns":["b"],"cells":[{"row":0,"column":0,"value":"3"}]}}`
returns `{"result":{"rows":["a"],"columns":["b"],"cells":[{"row":0,"column":0,"value":"6"}]}}`. Exact decimal strings retain widened integer values.
