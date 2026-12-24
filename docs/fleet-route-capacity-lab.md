# Fleet capacity and distribution route research

Evaluate explicit hypothetical fleet alternatives serving one synthetic
set of customers from one depot. The stock exact capacitated vehicle
route atom computes a least-cost full service witness for each proposed
capacity and maximum vehicle count. The formula adds explicit fleet
reservation and modeled running costs, preserves infeasible alternatives
with the entire unserved customer list, and exposes three-dimensional
Pareto frontiers and review limits.

[Open the laboratory](../examples/fleet-route-capacity-lab/README.md)
with a single editable Loom bundle, its portable JSON equivalent, six
ready Studio Workspaces and independent set-partition/route enumeration
oracle.

A route starts and ends at the same modeled depot, visits customers
without splitting demand, and consumes at most one reserved vehicle.
The matrix is a supplied directed nonnegative route-unit matrix, not
geographic measurements. Distances, capacity, costs, and route lengths
are artificial integer units. Road legality, time windows, driving
hours, actual fuel, driver availability, service times, vehicle
specifications, dispatch and real delivery are not modeled. No data
source, navigation, scheduling, transaction or physical transport
is contacted or executed. A shortlist is an explicit review result,
not a choice to acquire, reserve, drive or dispatch anything.
