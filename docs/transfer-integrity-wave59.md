# Saved binary transfer integrity and recovery (Wave59)

Eight pure operations for caller-supplied saved or synthetic bytes. They do
not read files, contact peers, transmit data, access credentials, persist
state or authenticate an external source. All byte strings are canonical
padded standard Base64 (strict decode and exact re-encode), including empty
where allowed. All SHA-256 digests are lowercase 64-character hexadecimal.
Malformed/capped inputs and cancellation cause whole refusal, no partial
success. Bounds apply to each operation, not an unlimited streaming system.

## Systematic erasure shards

**`encoding.build_systematic_erasure_shards(data:array,parity_count:int64)`**
accepts 2–12 equal nonempty data shards (each 1–8192 bytes) and 1–4 parity
shards. The first k output shards are the original bytes. Over GF(256)
with polynomial x^8+x^4+x^3+x^2+1 (0x11d), parity row i (zero based among
all k+p rows) and data column j uses multiplicative inverse of
(j XOR (16+i−k)). Parity bytes are the XOR sum of products. The disjoint
Cauchy coordinates give a systematic matrix whose any k distinct rows
are invertible. This is an explicit local coding convention, not a
claim of compatibility with arbitrary Reed–Solomon libraries.

**`encoding.recover_systematic_erasure_shards(shards:array,data_count:int64,parity_count:int64)`**
accepts exactly k+p slots in original order, null means known erasure.
Non-null shards must have equal positive size ≤8192. Select the first k
available rows, invert the GF matrix, reconstruct all k+p shards, then
compare every supplied shard byte-for-byte. If they disagree, conflict
refusal; if fewer than k available, return recoverable=false and null
shards with known shard length (0 if all erased). Successful output of
both operations is `{recoverable,data_count,parity_count,shard_bytes,shards}`,
where shards contains the entire exact systematic sequence. The guarantee
is **known erasures of honest shards**, not arbitrary unknown-error
correction or authenticity. Even inconsistent-origin data might form
a different valid codeword; exactly k arbitrary rows always determine
one candidate, so additional trusted hashes are needed for integrity.

## Hamming SECDED fixed word coding

**`encoding.encode_hamming_secded_words(data_base64:string)`** requires
0–8192 bytes divisible by 8. Each consecutive 64-bit payload word is
placed in the non-power-of-two positions 1..71, positions 1,2,4,8,16,32,64
store even Hamming checks, position 72 makes total parity even. MSB-first
bit numbering within stored bytes; 9 output bytes per word. Returns
`{word_count,code_base64}`.

**`encoding.decode_hamming_secded_words(code_base64:string)`** accepts
0–9216 bytes divisible by 9. For each word compute parity syndrome on
positions 1..71 and full-word odd parity. Zero syndrome/even parity:
clean. Odd parity and syndrome 1..71: flip indicated bit. Odd parity
and zero syndrome: flip bit 72. Nonzero syndrome/even parity or syndrome
>71: uncorrectable. Return
`{decodable,data_base64,words:[{word,state,corrected_bit}]}` where
word is zero-based, corrected_bit one-based or null; states clean,
corrected, uncorrectable. Any uncorrectable word makes the whole
data_base64 null; no partial payload. Under the model of at most two
flipped bits **per word**, exactly one can be corrected and two detected.
With three or more flips, erroneous correction or silent acceptance is
possible. These are not safety, transport or cryptographic assurances.

## Saved Merkle leaf proof

**`digest.build_saved_merkle_leaf_proof(leaves:array,index:int64)`**
accepts 1–128 ordered Base64 leaves, each 0–4096 bytes and aggregate
≤256 KiB; index is zero based. Frame integers unsigned 64-bit big
endian. Leaf = SHA256(0x00 || index || byte length || bytes); tree node
= SHA256(0x01 || left32 || right32). Recursively split sequence into
floor(n/2) left leaves and remaining right leaves, no duplicated padding;
singleton tree is its leaf hash. Root =
SHA256(0x02 || leaf count || tree node). Returns
`{root,count,index,siblings}` with sibling digests leaf-up, exact required
depth (0 for singleton, ≤7). Root binds exact ordered leaves and count
under this defined construction; not RFC6962 interoperability.

**`digest.verify_saved_merkle_leaf_proof(leaf_base64,index,count,siblings,expected_root) -> bool`**
accepts exact count 1..128, index within count, leaf 0..4096 bytes, exact
number of valid lowercase sibling hashes. Derive every left/right
direction from count/index (no externally supplied direction), and
compare reconstructed root to expected_root. Malformed proof refused;
well-formed incorrect proof returns false. Only verification against
an independently trusted expected root supports a membership claim,
subject to hash assumptions; no publisher identity, signature,
freshness, timestamp, or evidence that root itself was reviewed.

## Binary matching and deterministic chunk planning

**`binary.locate_rolling_block_matches(reference_base64,target_base64,block_size)`**
accepts saved reference/target each 0–128 KiB, block_size 8..4096. Split
reference into nonoverlapping full blocks (≤1024; trailing partial
bytes reported and deliberately ignored). Locate every matching full
reference block at every possible byte offset of target, overlaps and
duplicate reference blocks retained. Weak checksum A=sum(bytes), B=sum
((block_size−zero-based position)×byte), each modulo 65521. Slide in O(1)
checksum update; only candidate windows get SHA-256 and exact byte
comparison. Result `{block_size,reference_blocks,ignored_reference_tail_bytes,
matches:[{reference_block,reference_start,target_start,sha256}]}`, order
target offset then reference block ordinal. Refuse more than 4096 matches
or 1,000,000 weak-candidate checks (even false candidates); no truncated
list, no reconstruction/delta compression claim, no collision-only
matching.

**`binary.plan_content_defined_chunks(data_base64,min_size,max_size,mask_bits)`**
accepts 0–256 KiB, min_size 32..4096, max_size min_size..16384, mask_bits
4..16. Rolling polynomial mod 2^64 on last at most 32 bytes of the
current chunk: base 257, each byte value+1, oldest byte highest power.
Reset window at cut. Cut at max length first (reason max), else at
length≥min and low mask_bits zero (hash), else only at final byte
(end). Emit ordered `[{start,end,sha256,reason}]` with half-open offsets
and exact SHA-256 of each chunk; empty input emits empty records. Final
chunk may be shorter than min; if final byte also hits max/hash, that
reason wins. Deterministic segmentation, not a guarantee of matching
boundaries after arbitrary edits, target average, compression ratio,
deduplication savings, random hashing or external identity.

The [editable 13-step synthetic transfer lab](../examples/transfer-wave59/README.md)
uses actual shard build output, checked splice to model erasures, and
actual recovery. Actual Hamming encoder output feeds decoder. A native
proof's siblings feed verification against a separately supplied
synthetic expected root. Independent rolling block matching and chunk
planning illustrate saved content comparison. Source-only reference
checks and planned native tests are not actual native execution.
