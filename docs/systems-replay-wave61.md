# Saved memory and storage systems replay (Wave61)

Eight deterministic pure operations over saved or synthetic caller-provided
traces. They do not read hardware, processes, memory, logs, files, network
or production telemetry; they do not allocate real memory, write disks,
recover an actual database or schedule real requests. These are explicit
finite models, not predictions of hardware performance, durability,
security, reliability or throughput. Each event record is closed. IDs/keys
are nonempty literal decoded UTF-8 strings up to 64 bytes, no normalization.
Ordinals are zero-based arrival positions. Bounds and malformed inputs
cause whole refusal, not a partial result; cancellation is checked between
bounded units of work. Valid modeled unavailability remains an explicit
trace event instead of refusing the rest of the trace.

## Cache and translation

**`metrics.replay_set_associative_writeback_cache_int(events,block_size,sets,ways)`**
takes up to 1024 `{kind:"read"|"write",address:int64}` records in arrival
order; addresses nonnegative, positive signed block_size, sets 1–64,
ways 1–8. Block=floor(address/block_size), set=block modulo sets. Model
is cold, set-associative LRU (oldest to newest per set), write-allocate on
miss and write-back dirty bit. Every miss counts one abstract line read,
including write misses; whole-line overwrite optimization is not modeled.
Dirty eviction counts one writeback. No implicit flush on trace end.
Result `{hits,misses,line_reads,dirty_writebacks,trace,sets}`; trace
`[{ordinal,block,set,hit,evicted_block,writeback}]` (null eviction when
absent) and sets in ordinal order `[{set,lines:[{block,dirty}]}]` with
lines oldest first. No real cache timing, coherency or physical memory model.

**`metrics.replay_asid_tagged_tlb_int(events,entries,walk_levels)`**
takes up to 1024 closed events: `{kind:"switch",asid}` sets current ASID;
`{kind:"access",page:int64}` requires current ASID and nonnegative virtual
page; `{kind:"invalidate",asid,page}` removes exact tag/page;
`{kind:"invalidate_asid",asid}` removes all entries for that tag;
`{kind:"flush"}` removes all entries but retains current ASID. Switch does
not evict other ASIDs. Capacity 1–128, walk_levels 1–8, cold fully associative
LRU by (ASID,page); miss adds entry and exactly walk_levels abstract walk
reads. ASID reuse is caller-managed: explicitly invalidate before reuse,
otherwise the model treats identical ASID as same logical address space.
No real page table, permission, translation data, page-walk caching or
ASID allocation. Result `{current_asid,hits,misses,walk_reads,invalidated,
evictions,trace,entries}`. Trace `[{ordinal,kind,hit,walk_reads,invalidated,
evicted,current_asid}]`, nonaccess hit null, eviction null or `{asid,page}`.
Final entries oldest first, current_asid null if no switch.

## Allocator and copy-on-write

**`metrics.replay_buddy_allocator_int(events,arena_order)`**:
arena 2^order units, order 0–20, initially free. Up to 1024
`{kind:"alloc",id,size:int64>0}` and `{kind:"free",id}` events.
Alloc rounds up to power-of-two reserved units; selects the smallest
free block order that fits, then lowest base at that order, splits
toward lower half, storing high siblings. Free coalesces exact buddy
(base XOR block size) if free until no pair. Live ID reuse invalid;
unknown free invalid; unavailable size or fragmentation returns state
unavailable without mutation. Requested/reserved totals count live
allocations; internal fragmentation=reserved−requested. Peak reserved
tracks sampled post-event state, not temporary real allocator overhead.
Result `{arena_size,requested_total,reserved_total,internal_fragmentation,
peak_reserved,failed_allocations,allocations,free_blocks,trace}`. Live
allocations sorted ID `{id,base,requested,reserved}`, free blocks sorted
size then base `{base,size}`. Trace `{ordinal,id,state,base,reserved_units,
requested_total,reserved_total}` (state allocated/freed/unavailable,
base and reserved_units null for unavailable).

**`metrics.replay_copy_on_write_pages_int(events)`** up to 1024 events:
`{kind:"create",pid}`, `{kind:"map",pid,page:int64}`,
`{kind:"fork",pid,child}`, `{kind:"write",pid,page}`,
`{kind:"unmap",pid,page}`, `{kind:"exit",pid}`. Initially no process.
Nonnegative page index, map new virtual page chooses new monotonically
increasing physical ordinal (starts 0); fork creates new process
sharing all existing mappings; write copies only if reference count
>1, otherwise private write; unmap/exit drop references and remove
physical page when last disappears. No file-backed pages, shared-memory
exceptions, aliases within one process, page faults, data contents or
physical ordinal reuse. Process IDs may be reused after exit; physical
ordinals never reused. Cap 64 live processes and 4096 total live mappings;
exceeding is whole limit refusal, not modeled OOM. Result
`{live_physical,peak_physical,cow_copies,allocated_physical_total,mappings,
processes,trace}`; processes sorted pid, pages ordinal
`{page,physical_page,references}`. Trace
`{ordinal,pid,state,physical_page,live_physical,mappings}`, physical
page null for create/fork/exit or concrete affected ordinal on page events.

## Abstract WAL and segment cleaning

**`metrics.replay_wal_checkpoint_crashes_int(events)`** up to 1024:
`{kind:"append",key,value}` sets signed int64 or deletes with null;
`{kind:"flush"}` makes all queued records durable atomically in this
abstract model; `{kind:"checkpoint"}` copies current durable logical
map as checkpoint and discards durable log prefix, retains unflushed
suffix; `{kind:"crash"}` discards all volatile records, reconstructs
visible and durable map from checkpoint and remaining durable log.
Initially empty, not actual disk writes, fsync, torn records, transaction
isolation, recovery protocol, real journal format or persistence.
Result `{snapshot,durable,visible,durable_log_records,volatile_log_records,
lost_records,trace}` with maps as sorted rows `{key,value}` and
trace `{ordinal,kind,durable_log_records,volatile_log_records,
applied_or_trimmed,discarded}`. applied_or_trimmed is count newly
flushed on flush, prefix removed on checkpoint, durable suffix replayed
on crash, zero on append. lost_records cumulative volatile records
discarded (not distinct lost keys).

**`metrics.replay_append_only_segment_cleaning_int(events,segments,segment_capacity)`**
initially empty, 2–16 fixed segments of 1–64 equal record slots, active
segment 0; up to 1024 events `{kind:"put",key}`, `{kind:"drop",key}`,
`{kind:"clean",segment:int64}`. Put appends within active segment, or if
full picks lowest empty segment. Successful put makes prior version
invalid; unavailable if no room under that explicit active/empty
policy, even if another nonactive segment has unused tail. Drop
invalidates current key (unknown invalid) without appending a tombstone:
logical model only, not durable deletion recovery. Clean a nonempty
victim by copying its still-live records in original slot order to the
lowest distinct empty segment if needed, updating locations, erasing
victim. No implicit clean; no spare and live data means unavailable
without change; zero live records can erase directly; empty victim
already_empty. Cleaning never changes active segment (if active is
victim it becomes empty and remains active). Each successful put writes
one unit, each copied live record one unit; erase counted separately.
Result `{logical_writes,copy_writes,physical_writes,erases,drops,occupied,
live,invalid,segments,locations,trace}`, final segments by ordinal
`{segment,occupied,live,invalid}`, current locations sorted key
`{key,segment,slot}`; trace `{ordinal,kind,state,segment,copied}`
(segment null for drop/unavailable put). No crash, wear, byte capacity,
background cleaning policy or device I/O.

## Disk seek and parity write accounting

**`metrics.replay_disk_sstf_arrivals_int(requests,start_tick,initial_head,seek_ticks,service_ticks)`**
up to 256 closed `{arrival:int64,cylinder:int64}` requests, signed
arrival/start, nonnegative cylinders/initial_head/seek_ticks, positive
service_ticks. One abstract head, nonpreemptive; when idle select any
request arrived by current tick minimizing absolute cylinder distance,
tie smallest input ordinal. If none, jump to next arrival. Duration =
distance×seek_ticks+service_ticks. All tick and aggregate arithmetic
widens; time/distance totals decimal strings, individual cylinder and
distance int64. Return `{distance,seek_time,end_tick,final_head,schedule}`,
schedule `[{ordinal,from,to,start,end,distance}]`. No rotational latency,
queue merging, multihead, starvation bound or global seek optimality;
SSTF is a deterministic policy replay, not a claimed optimum.

**`metrics.account_batched_parity_stripe_writes_int(writes,data_disks)`**
up to 1024 closed `{batch:int64,block:int64}`, nonnegative both,
batch IDs nondecreasing. One abstract parity block per stripe of
2–16 data blocks. Stripe=floor(block/data_disks), position=block modulo
data_disks. Coalesce repeated same data block inside same batch/stripe.
For t distinct touched data positions, full stripe reads0 and writes
t+1; partial stripe chooses smaller read count of read-modify-write
(t+1 reads: old touched data plus old parity) and reconstruct-write
(data_disks−t reads: untouched old data), tie read-modify-write. Both
write t+1. No parity encoding/erasure, real RAID layout, stripe lock,
cache, journal, crash consistency or actual I/O. Return
`{logical_requests,unique_data_writes,coalesced_duplicates,physical_reads,
physical_writes,stripes}` with rows `{batch,stripe,positions,strategy,
reads,writes}` sorted batch/stripe, positions ascending, strategies
full_stripe/read_modify_write/reconstruct_write. Counts of abstract
block operations only; not measured amplification or latency.

See the [editable 11-step synthetic systems lab](../examples/systems-wave61/README.md).
It exercises each saved model independently and composes the actual stripe
read/write counts into a typed I/O count total. The Python reference uses
access timestamps instead of linked LRU state, maximal free-block
reconstruction from unit occupancy, page refcount recomputation, WAL
replay from lists, explicit live-cell scan, direct request selection and
grouped touched sets. Native execution and reference-only checks are
distinguished in receipts.
