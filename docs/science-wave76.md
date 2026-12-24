# Exact finite scientific simulation laboratory

Eleven pure mathematical models on caller-supplied finite parameters.
No empirical calibration, biological or medical prediction, real
resource operation, chemical recipe, real system control, stability
guarantee outside specified discrete scheme, or inferred continuous
trajectory. Integer input arithmetic widens before differences/products;
reduced rational strings (integers have no slash). Rational parameter
objects {numerator,denominator} require positive denominator. Every
trajectory includes step/generation zero and the requested final step.
Bounded inputs and work, cancellation at parsing/outer loops and before
1 MiB whole output cap; no partial results.

## Population and compartment models

* `science.galton_watson_population_pmf_int(initial,offspring_weights,generations)`:
  initial 0–64 individuals, 0–6 generations, array 1–9 nonnegative
  relative integer weights ≤1,000,000 each, positive total; index is
  offspring count. Each individual has IID offspring with this law,
  independently across generations, no immigration or capacity.
  Compute probability generating convolution for conditional offspring
  sums then exact mixture per generation. Reject if theoretical maximum
  occupied support (initial×highest positive offspring^generation)
  exceeds 64 at any step; no truncation or overflow bucket. Trailing
  zero-weight offspring categories do not enlarge theoretical support.
  PMF by count includes all positions up to maximum (including zeros)
  and extinction probability for each generation.
* `science.neutral_wright_fisher_mutation_pmf_int(population,initial_count,mutation_forward,mutation_backward,scale,generations)`:
  fixed haploid population 1–24, initial focal type count 0…N,
  0–8 generations. Mutation weights 0…scale; scale 1…1,000,000.
  Forward means other→focal, backward focal→other. Neutral random
  parental sampling with replacement, per-new-individual focal
  probability p = (k/N)(1−backward/scale)+(1−k/N)(forward/scale).
  Binomial conditional next count, exact mixture. Output full N+1
  probabilities and expected count. No selection, real genetic
  inference, population projection or medical claim.
* `science.leslie_age_projection_int(initial,fecundity,survival,scale,terminal_retains,steps)`:
  2–16 age classes, nonnegative initial expected counts, positive
  scale, same-length nonnegative fecundity weights (can exceed scale)
  and survival weights 0…scale. Per step births into class 0 from
  start-of-step all ages, survivor fractions move one age forward;
  terminal survivors stay only when terminal_retains=true; closed
  terminal requires its survival weight zero. Deaths are initial
  counts minus all survivors; next total=previous+births−deaths.
  0–32 steps, expected fractional cohort counts, no real forecast.
* `science.density_consumer_resource_steps_int(resource,consumer,capacity,growth,encounter,conversion,mortality,steps)`:
  nonnegative initial abstract resource R and consumer C, positive
  capacity K, nonnegative rational growth a and encounter b, conversion
  c and mortality m each in [0,1]. Simultaneous unit-step map
  R' = R + aR(1−R/K) − bRC; C' = (1−m)C + cbRC.
  0–8 steps; any negative next state refuses entire run, no clipping.
  This is a discrete model, not a continuous solution, ecological
  fit or real population intervention.
* `science.sir_mass_conserving_steps_int(susceptible,infectious,removed,contact,removal,steps)`:
  abstract closed S/I/R compartments, integer initial counts≥0,
  positive total N, rational beta/gamma in [0,1], 0–8 steps.
  Flows f=beta S I/N and g=gamma I calculated from old state;
  S'=S−f, I'=I+f−g, R'=R+g. Exact mass conserved.
  Synthetic mathematical illustration only, not a medical,
  epidemiological or policy prediction, no parameter calibration.

## Spatial numerical schemes

* `science.conservative_graph_diffusion_steps_int(initial,capacities,edges,scale,steps)`:
  2–32 nodes, nonnegative masses and positive integer capacities,
  0–128 unique unordered edges closed {from,to,conductance},
  0≤from<to<n, conductance>0, positive scale. Per unit step
  signed edge flux (conductance/scale)(mass_i/cap_i−mass_j/cap_j),
  simultaneous subtract/add. Require incident conductance weight
  sum ≤capacity_i×scale for every node (positivity condition).
  0–32 steps, exact nonnegative mass and total conservation, no
  physical geometry or continuous diffusion claim.
* `science.crank_nicolson_heat_steps_int(initial,ratio,steps)`:
  3–32 signed integer uniform grid node values, fixed first/last
  endpoint values equal to initial for all steps, rational r in [0,1]
  (diffusivity×Δt/Δx² supplied directly, restricted to ensure
  nonnegative coefficient weights), 0–16 steps. Solve on interior
  (I−r/2 L)u_new=(I+r/2 L)u_old with central second difference L
  and both old/new endpoint boundary contributions. Exact rational
  linear solves; no continuous error bound, unknown physical inputs,
  thermal system calibration or control.
* `science.periodic_upwind_transport_steps_int(initial,courant,steps)`:
  2–128 nonnegative cell amounts on periodic ring, rational Courant
  number c in [−1,1], 0–32 steps. First-order upwind update
  (1−|c|)u_i+|c|u_(i−sign(c) mod n). Exact total conservation,
  ±1 shifts and 0 identity. CFL domain checked, no discretization
  error guarantee or real transport prediction.

## Abstract discrete and mechanical simulations

* `science.audit_stoichiometric_extent_replay_int(initial,changes,conservation_vectors,events)`:
  1–32 abstract nonnegative integer inventory quantities, 1–32
  signed integer change vectors of same dimension, 1–16 nonzero
  caller conservation vectors (signed integers) also same dimension.
  Require every change dotted with every conservation vector is zero
  exactly. 0–256 closed {reaction,extent} events: valid change ordinal,
  nonnegative integer extent; inventory += extent×change and every
  component must remain nonnegative (otherwise entire run refuses).
  Emit step, exact widened inventory and conserved dot products.
  Pure formal stoichiometry/ledger arithmetic; no real materials,
  reaction rates, recipes, synthesis, lab instructions or physical
  safety claims.
* `science.elementary_cellular_ring_steps_int(initial,rule,steps)`:
  2–128 integer bits (0/1 not bool) on a periodic ring, rule 0–255,
  0–256 steps. Next bit = rule bit at index 4×left+2×center+right,
  simultaneous updates using wraparound. Output bit strings for all
  steps, first repeated state witness {first_step,repeat_step,period}
  or null if not observed within horizon. Continues through requested
  horizon even after repeat; no unobserved period or arbitrary
  dynamical-system claim.
* `science.harmonic_verlet_steps_int(position,momentum,stiffness,step_size,steps)`:
  unit-mass linear harmonic oscillator, signed integer q,p, rational
  k≥0 and h>0, require k h²<4, 0–32 steps. The strictly bounded
  discrete harmonic oscillator interval is 0<k h²<4; k=0 is
  deliberately accepted as free drift (momentum constant, position
  can grow linearly), not bounded oscillation. Kick-drift-kick
  p_half=p−h k q/2; q'=q+h p_half; p'=p_half−h k q'/2.
  Emit position, momentum and diagnostic H=(p²+kq²)/2 at each step.
  Symplectic finite integrator, computed energy generally differs
  from continuous constant energy. No physical hardware/control,
  continuous solution accuracy or stability beyond model assumptions.

[Editable eleven-operation scientific simulation lab](../examples/science-wave76/).
