# Finite simplicial topology laboratory

The editable JSON/Loom formula contains independent typed branches on synthetic complexes. Starter results:

- triangle boundary has Betti [1,1,0,0] and explicit edge cycle; filling the triangle kills the H1 bar born1 at time2;
- triangle relative to its boundary gives relative Betti [0,0,1,0], inclusion-induced H1 rank0;
- metric Rips filtration and actual set-intersection nerve; elementary triangle collapses leave vertex2;
- oriented harmonic chain basis [1,-1,1] on triangle edges;
- finite diagram bottleneck1, persistence landscape rank areas7/4 and1/4, total2.

With stock binary from containing source:
    
    atomloom run examples/topology-wave92/formula.json --input examples/topology-wave92/input.json
    atomloom run-text examples/topology-wave92/formula.loom --input examples/topology-wave92/input.json
    python3 examples/topology-wave92/check.py /absolute/path/to/atomloom <sha256>

Inspect and edit each branch in Studio. No external data or empirical inference. [Full contracts](../../docs/topology-wave92.md).
