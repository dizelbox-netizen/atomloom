# Factor probability and information propagation lab

Every branch is a stock pure atom. Edit the structured inputs and formula to inspect different finite models, scopes, evidence, elimination order and message rounds. The starter fixture:

- factor partition 10, marginal [3/10,7/10]; min-fill peak four cells; conditional MAP [1,1] mass 2/5;
- exact tree beliefs [3/10,7/10] and [2/5,3/5]; finite loopy messages displayed separately (not guaranteed exact); each factor-cell gradient 1;
- CNF satisfaction 3/4 and both conditional probabilities 2/3;
- one mixture EM step preserves likelihood 1/16 in the symmetric example; Dempster conflict 1/4 and combined masses 1/3 each;
- maximal coupling TV 1/2 and equality probability 1/2; independent-prior posterior envelope [2/5,6/7].

With a stock binary built from the containing source:
```sh
atomloom run examples/factor-wave86/formula.json --input examples/factor-wave86/input.json
atomloom run-text examples/factor-wave86/formula.loom --input examples/factor-wave86/input.json
python3 examples/factor-wave86/check.py /absolute/path/to/atomloom <sha256>
```
Use Studio to inspect each branch and its typed input/output. No actual data, real-world inference, survey or external actions. [Contracts and limits](../../docs/factor-wave86.md).
