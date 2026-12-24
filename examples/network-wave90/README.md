# Exact network-science laboratory

Edit the structured input graph and see each operation and output. This synthetic starter has three short graphs, not an external social network.

- path of three vertices: central vertex betweenness1, edges2, endpoint harmonic3/2, Katz [10/7,12/7,10/7], directed PageRank [4/17,6/17,7/17], degree assortativity−1;
- two disjoint pairs: supplied modularity1/2, greedy merges both pairs with exact gains3/8 each and final1/2, normalized cut0;
- triangle: each edge truss3, directed cycle triad mask25, Burt constraint9/8 per node.

With stock CLI built from this containing source:
```sh
atomloom run examples/network-wave90/formula.json --input examples/network-wave90/input.json
atomloom run-text examples/network-wave90/formula.loom --input examples/network-wave90/input.json
python3 examples/network-wave90/check.py /absolute/path/to/atomloom <sha256>
```
Open in Studio to inspect or change each independent pure branch. All outputs are exact mathematical quantities, no external network actions or empirical influence claim. [Contracts](../../docs/network-wave90.md).
