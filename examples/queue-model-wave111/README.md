# Editable queue and availability laboratory

Open formula.loom (or formula.json) and input.json in Workspace, explicitly preview, then compare expected.json. The eleven independent steps run only pure finite deterministic mathematical models. Edit arrivals, quantum, service, PMFs, repairers and switch weights and observe timeline/PMFs. No actual job dispatch or reliability claim.

Baseline hand checks: SRPT chooses jobs 0,2,1,2,2,0,0,0,0; second fork job joins at 4; second polling job completes at 6 because gate closed; bulk service occupies [1,4) and [4,7); hedged job 0 finishes on primary at 5, both final attempts consume a tick and primary wins tie; AoI area 13/2; renewal first-failure survival at tick1 is 1/2; repair next count masses 1/4,1/2,1/4; cold-spare failed-switch CDF reaches 1/2 at tick2.

Run `python3 -B check.py --oracle-only` for independent reference fixtures. Native dual DSL checker takes explicit CLI path and independently verified binary SHA-256; source draft does not claim native execution. See docs/queue-model-wave111.md.
