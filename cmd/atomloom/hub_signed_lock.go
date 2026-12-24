package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"path/filepath"
	"strings"

	"filippo.io/edwards25519"
	al "github.com/dizelbox-netizen/atomloom"
)

// The domain includes a NUL terminator; the message is the exact lock bytes,
// including the canonical final LF. This is ordinary Ed25519, not Ed25519ph.
const hubSignedLockDomain = "atomloom/hub-lock/v1\x00"

func hubSignedLockCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if ctx == nil || len(args) < 10 || (len(args)-8)%2 != 0 || args[0] != "verify-signed-hub-lock" ||
		args[2] != "--signature" || args[4] != "--trusted-key" || args[6] != "--expect-key" || !formulaPin(args[7]) {
		return nil, al.Reject(al.Invalid)
	}
	if (len(args)-8)/2 > maxHubPacks {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	add := func(p string) bool {
		if !formulaOptionPath(p) || strings.IndexByte(p, 0) >= 0 {
			return false
		}
		absolute, e := filepath.Abs(p)
		if e != nil || seen[absolute] {
			return false
		}
		seen[absolute] = true
		return true
	}
	if !add(args[1]) || !add(args[3]) || !add(args[5]) {
		return nil, al.Reject(al.Invalid)
	}
	for i := 8; i < len(args); i += 2 {
		if args[i] != "--pack" || !add(args[i+1]) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	key, e := readHubFile(args[5], ed25519.PublicKeySize)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(key) != ed25519.PublicKeySize {
		return nil, al.Reject(al.Invalid)
	}
	if appShadowSHA(key) != args[7] {
		return nil, al.Reject(al.Conflict)
	}
	// Go Ed25519 verifies the signature equation; reject malformed,
	// noncanonical or small-order public keys before any signature read.
	point, e := new(edwards25519.Point).SetBytes(key)
	if e != nil || !bytes.Equal(point.Bytes(), key) {
		return nil, al.Reject(al.Invalid)
	}
	if new(edwards25519.Point).MultByCofactor(point).Equal(edwards25519.NewIdentityPoint()) == 1 {
		return nil, al.Reject(al.Denied)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	signature, e := readHubFile(args[3], ed25519.SignatureSize)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(signature) != ed25519.SignatureSize {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := readHubFile(args[1], hubLockMaxBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	message := append([]byte(hubSignedLockDomain), raw...)
	if !ed25519.Verify(ed25519.PublicKey(key), message, signature) {
		return nil, al.Reject(al.Denied)
	}
	lock, pins, e := hubDecodeLock(raw)
	if e != nil {
		return nil, e
	}
	if (len(args)-8)/2 != len(lock.Packs) {
		return nil, al.Reject(al.Conflict)
	}
	// Only now may the existing compile-only verifier open any manifest.
	// No second open of the signed lock or public key: the exact authenticated
	// bytes and decoded pins flow into the ordinary closure verifier.
	pin := appShadowSHA(raw)
	if _, e = hubResolveLock(ctx, s, lock.Operation, args[8:], 2, raw, pins, pin); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{
		"schema": int64(1), "status": "verified", "profile": "ed25519-hub-lock-v1",
		"sha256": pin, "key_sha256": args[7], "operation": lock.Operation,
		"plan_sha256": lock.PlanSHA256, "packs": len(lock.Packs),
	}, nil
}
