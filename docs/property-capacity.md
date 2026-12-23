# Read committed capacity for a local property registry

```sh
atomloom property-capacity --store /path/to/your/local-registry
```

This optional command validates and reads the existing committed registry
without running a formula, creating a store, or changing the default
property-status or HTML responses. It reports imports_used, imports_max,
last_committed_captured_at, and batch_cap_reached. A successful import with
no events still counts toward the batch cap. A missing or invalid store is
an error, not an empty registry report.

The scan, state and record byte caps; listing and history-point caps; and
combined HTML row cap are separate ceilings, not reservations. Imports
can hit another bound before the batch cap, and a valid committed registry
can be too large for the HTML view. This command does not infer failed
attempts, scheduler state, or guarantee that another import will fit.
