# Verify an independently signed Hub dependency lock offline

A [Hub dependency lock](applications.md#verify-a-relocated-hub-dependency-set)
identifies exact local manifests and the compiled pure root operation. A hash
alone does not authenticate its source. This optional Ed25519 verification
profile checks that an independently trusted key signed those exact lock bytes,
and checks the same complete compiled manifest set against the current native
catalog. Neither command installs packages, executes formulas, fetches files,
or publishes anything. The ordinary unsigned lock commands are unchanged.

## File and signature contract

* `LOCK`: the exact canonical output bytes of `hub-lock`, including its final
  LF. No reformatting, newline conversion, extra fields, or duplicate keys.
* `SIGNATURE`: exactly 64 raw bytes, standard Ed25519 detached signature of
  `UTF8("atomloom/hub-lock/v1") || 0x00 || LOCK`. This is not Ed25519ph,
  not a signature of the SHA-256 digest, and not PEM, Base64, or hex text.
* `PUBLIC_KEY`: exactly 32 raw Ed25519 public key bytes, not text or PEM.
* `KEY_SHA256`: 64 lowercase hex characters, the SHA-256 of those exact 32
  bytes, obtained from an independent trusted channel. Do not derive your
  trust pin from the unverified key received with the lock.

The external signer must use this domain and exact bytes; AtomLoom does not
load a private key, generate a key, or offer a signing command in this profile.
No key supplied inside a lock can substitute for the explicitly pinned key.

```sh
atomloom verify-signed-hub-lock reviewed.lock.json \
  --signature reviewed.lock.sig --trusted-key trusted-public.raw \
  --expect-key "$KEY_SHA256" --pack dependency.pack.json --pack root.pack.json
```

Give the complete explicitly named pack set in any order. The command first
checks the independently pinned key is a canonical encoded, on-curve point
that is not of small order, then checks the bounded signature and lock files
and verifies the signature, then validates canonical lock structure and pack
count. Only after those checks can it read a pack manifest. It compiles the
same pinned set to verify the exact plan hash and canonical lock; it does not
invoke any atom. Files are bounded regular local files (terminal symlinks are
refused); keep containing directories trusted. No directories are searched.

The result is a JSON receipt with `schema: 1`, `status: "verified"`,
`profile: "ed25519-hub-lock-v1"`, lock `sha256`, `key_sha256`, `operation`,
`plan_sha256`, and the count `packs`. Success means that exact signature
and compiled closure matched. It does not prove the named publisher's real
identity, private-key custody, signature timestamp, revocation status,
current version or freshness, full prime-subgroup membership, legitimate key
generation, authorization to execute, or safety of formula
logic or native atom implementations. Use a reviewed catalog build and
review the formula independently. There is no automatic installation,
trust-on-first-use, key discovery, or downgrade fallback. A failure emits no
success receipt; unsigned verification remains an explicitly different command.

The public-point admission uses the pinned `filippo.io/edwards25519 v1.2.0`
module (BSD-3-Clause; [license notice](third-party-edwards25519-LICENSE.txt)).
It does not implement its own curve math or replace standard Go Ed25519
signature verification. Independently trust a legitimately generated key.
