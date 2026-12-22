# Plan a DAG on identical slots

`graph.list_schedule_int@1.0.0 {nodes:records,edges:records,slots:int64}
→ object` computes one deterministic non-preemptive list schedule. It does
not queue, execute, reserve resources, use a real clock, or start workers.
It assumes identical slots, one slot per task, all tasks initially available
except for dependencies, and no deadlines, releases, outages or calendars.

- Each of up to 1,024 nodes is exactly `{id:string,duration:int64}`,
  with positive duration. IDs are literal case-sensitive ASCII (letter
  followed by letters, digits, underscores or hyphens), unique, ≤64 bytes.
- Each of up to 4,096 edges is exactly `{from:string,to:string}` between
  known tasks. The graph must be acyclic; self-edges, duplicates and unknown
  endpoints are invalid. Slots is an integer 1–1,024, even for an empty graph.
- At tick zero and at each finish event, all completions at that instant
  release their slots and dependencies **before** assigning any new task.
  Fill free slots with ready tasks by lexical ID, assigning the smallest
  available one-based slot. Advance only to the next finish event.
- Return `{intervals,makespan,peak}`; each original task occurs once as
  `{id,slot,start,end}` in dispatch order with half-open `[start,end)`.
  The ticks are exact int64 in caller units, the makespan is the last
  finish tick, and peak counts simultaneously active tasks. Empty graphs
  return zero/zero with an empty interval list. Unrepresentable end times,
  invalid graphs, cancellation and an encoded report over 256 KiB produce
  no partial schedule.

This is a work-conserving heuristic, not an optimizer. With two slots and
ready tasks `a=4,b=4,z=7`, the lexical schedule finishes at 11; starting
`z` on one slot and `a,b` on the other instead is feasible at 8. The separate
critical path (7 in this example) is a lower bound, not a slot schedule.
