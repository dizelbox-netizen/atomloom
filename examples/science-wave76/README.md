# Finite scientific model laboratory

Eleven synthetic mathematical model trajectories: branching, neutral
Wright–Fisher, age projection, consumer-resource, closed SIR toy
compartments, graph diffusion, Crank–Nicolson heat, periodic upwind
transport, abstract conserved inventory, cellular automaton ring,
and harmonic Verlet. No real population, medical or physical control
data, material recipes or predictions.

Example: branching extinction probability 5/8 at generation 2,
neutral expected focal count 1, exact SIR total 4, graph diffusion
total 2, heat interior 1/3 then 1/9, transport returns to initial
after three steps, conserved inventory dot product 3, automaton period
3, Verlet energy changes from 1/2 to 13/32 (not exact continuous
conservation).

Independent Python reference uses generating functions/individual
Bernoulli convolution, Leslie matrix multiplication, factored model
updates, exact flux transition matrices, full-boundary tridiagonal
elimination and discrete residuals, scatter transport, cumulative
extent reconstruction, explicit CA truth table and closed Verlet
linear map. Raw CLI stdout parity and typed JSON equality checked.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 99 case oracles and eleven-operation fixture.
Native dual-DSL, 13 whole refusals and focused Go checks remain pending.
