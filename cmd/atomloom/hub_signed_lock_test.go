package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestSignedHubLockOfflineVerifiedClosure(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, raw []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	hash := func(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		code := execute(t.Context(), args, &out, &stderr)
		if want == "" {
			if code != 0 || stderr.Len() != 0 {
				t.Fatalf("unexpected failure: %s", stderr.String())
			}
		} else if code != 1 || out.Len() != 0 || !bytes.Contains(stderr.Bytes(), []byte(`"code":"`+string(want)+`"`)) {
			t.Fatalf("wanted %s; got %d %s %s", want, code, out.Bytes(), stderr.Bytes())
		}
		return out.Bytes()
	}
	data := make([][]byte, 2)
	pack := make([]string, 2)
	for i, name := range []string{"mapper.pack.json", "lookup.pack.json"} {
		var e error
		data[i], e = os.ReadFile(filepath.Join("../../examples/pinned-map", name))
		if e != nil {
			t.Fatal(e)
		}
		pack[i] = write(name, data[i])
	}
	op := "local.mapper.item@1.0.0"
	raw := call("", "hub-lock", op, "--pack", pack[0], hash(data[0]), "--pack", pack[1], hash(data[1]))
	var expectedLock hubDependencyLock
	if e := json.Unmarshal(raw, &expectedLock); e != nil {
		t.Fatal(e)
	}
	lockPath := write("lock.json", raw)
	pub, private, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	defer clear(private)
	// Independent signer spells the wire domain literally, not the production
	// helper/constant. The synthetic private key never leaves test memory.
	sign := func(body []byte) []byte {
		return ed25519.Sign(private, append([]byte("atomloom/hub-lock/v1\x00"), body...))
	}
	sig := sign(raw)
	keyPath := write("key.raw", pub)
	sigPath := write("signature.raw", sig)
	args := []string{"verify-signed-hub-lock", lockPath, "--signature", sigPath, "--trusted-key", keyPath, "--expect-key", hash(pub), "--pack", pack[0], "--pack", pack[1]}
	replace := func(i int, v string) []string { x := append([]string(nil), args...); x[i] = v; return x }
	got := call("", args...)
	want, _ := json.Marshal(al.Inputs{"schema": int64(1), "status": "verified", "profile": "ed25519-hub-lock-v1", "sha256": hash(raw), "key_sha256": hash(pub), "operation": op, "plan_sha256": expectedLock.PlanSHA256, "packs": 2})
	if !bytes.Equal(bytes.TrimSpace(got), want) {
		t.Fatalf("receipt mismatch: %s", got)
	}
	reverse := append([]string(nil), args...)
	reverse[9], reverse[11] = reverse[11], reverse[9]
	if x := call("", reverse...); !bytes.Equal(got, x) {
		t.Fatal("receipt depends on pack path order")
	}
	// Unsigned legacy receipt and validation remain available and unchanged.
	legacy := call("", "verify-hub-lock", lockPath, hash(raw), "--pack", pack[1], "--pack", pack[0])
	old, _ := json.Marshal(al.Inputs{"status": "verified", "sha256": hash(raw), "operation": op, "plan_sha256": expectedLock.PlanSHA256, "packs": 2})
	if !bytes.Equal(bytes.TrimSpace(legacy), old) {
		t.Fatal("legacy receipt changed")
	}
	missing := filepath.Join(dir, "not-present.pack")
	gate := func(i int, v string) []string { x := replace(i, v); x[9] = missing; return x }
	badSig := bytes.Clone(sig)
	badSig[0] ^= 1
	call(al.Denied, gate(3, write("bad.sig", badSig))...)
	call(al.Denied, gate(3, write("other-domain.sig", ed25519.Sign(private, raw)))...)
	call(al.Denied, gate(1, write("tampered.lock", append(bytes.Clone(raw), ' ')))...)
	call(al.Conflict, gate(7, strings.Repeat("0", 64))...)
	otherPub, otherPrivate, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	clear(otherPrivate)
	otherKey := write("other.key", otherPub)
	call(al.Conflict, gate(5, otherKey)...)
	wrongTrusted := gate(5, otherKey)
	wrongTrusted[7] = hash(otherPub)
	call(al.Denied, wrongTrusted...)
	call(al.Invalid, gate(3, write("short.sig", sig[:63]))...)
	call(al.Limit, gate(3, write("long.sig", append(bytes.Clone(sig), 0)))...)
	call(al.Invalid, gate(5, write("short.key", pub[:31]))...)
	call(al.Limit, gate(5, write("long.key", append(bytes.Clone(pub), 0)))...)
	// Identity A and identity R with S=0 satisfy the usual signature equation
	// for every message. Refuse even an independently supplied matching
	// pin, regardless of whether a future stdlib also rejects the forgery.
	identity := make([]byte, 32)
	identity[0] = 1
	forged := make([]byte, 64)
	forged[0] = 1
	identityArgs := gate(5, write("identity.key", identity))
	identityArgs[7] = hash(identity)
	identityArgs[3] = write("identity-forgery.sig", forged)
	call(al.Denied, identityArgs...)
	identityArgs[3] = filepath.Join(dir, "missing.sig")
	call(al.Denied, identityArgs...) // point admission precedes signature open
	negativeZero := bytes.Clone(identity)
	negativeZero[31] = 0x80                                                                               // noncanonical sign bit for x=0
	fieldAlias, _ := hex.DecodeString("eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f") // y=p+1
	offCurve := make([]byte, 32)
	offCurve[0] = 2                                                                                     // canonical y=2 is not a point on Edwards25519
	lowOrder, _ := hex.DecodeString("26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85") // order 8
	for _, tc := range []struct {
		name string
		key  []byte
		code al.Code
	}{
		{"negative-zero", negativeZero, al.Invalid}, {"field-alias", fieldAlias, al.Invalid},
		{"off-curve", offCurve, al.Invalid}, {"order-four", make([]byte, 32), al.Denied}, {"order-eight", lowOrder, al.Denied},
	} {
		if len(tc.key) != 32 {
			t.Fatal("bad synthetic key fixture")
		}
		x := gate(5, write(tc.name+".key", tc.key))
		x[7] = hash(tc.key)
		x[3] = filepath.Join(dir, "missing.sig")
		call(tc.code, x...)
	}
	// Even a correctly signed malformed lock cannot open the sentinel pack.
	for i, bad := range [][]byte{append(bytes.Clone(raw), ' '), bytes.Replace(raw, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1), bytes.Replace(raw, []byte(`"schema":1`), []byte(`"schema":1,"extra":true`), 1)} {
		label := string(rune('a' + i))
		x := gate(1, write("malformed-"+label, bad))
		x[3] = write("malformed-sig-"+label, sign(bad))
		call(al.Invalid, x...)
	}
	call(al.Conflict, args[:10]...)
	call(al.Conflict, append(append([]string(nil), args...), "--pack", missing)...)
	call(al.Invalid, replace(11, pack[0])...)
	call(al.Conflict, replace(9, write("tampered-pack", append(bytes.Clone(data[0]), ' ')))...)
	call(al.Unavailable, replace(9, missing)...)
	changed := expectedLock
	changed.PlanSHA256 = strings.Repeat("0", 64)
	changedRaw, _ := json.Marshal(changed)
	changedRaw = append(changedRaw, '\n')
	changedArgs := replace(1, write("changed-plan.lock", changedRaw))
	changedArgs[3] = write("changed-plan.sig", sign(changedRaw))
	call(al.Conflict, changedArgs...)
	// Terminal symlinks are refused for every input type, without follow.
	for _, i := range []int{1, 3, 5, 9} {
		link := filepath.Join(dir, "symlink-"+string(rune('a'+i)))
		if e := os.Symlink(args[i], link); e != nil {
			t.Log("symlink unavailable on this host")
			continue
		}
		call(al.Unavailable, replace(i, link)...)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := hubSignedLockCommand(ctx, std.Registry().Snapshot(), args); v != nil || !al.Is(e, al.Canceled) {
		t.Fatal("canceled verification succeeded")
	}
	for i, p := range pack {
		x, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(x, data[i]) {
			t.Fatal("verification mutated a pack")
		}
	}
	for p, original := range map[string][]byte{lockPath: raw, sigPath: sig, keyPath: pub} {
		x, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(x, original) {
			t.Fatal("verification mutated input")
		}
	}
}

func TestSignedHubLockDoesNotDispatch(t *testing.T) {
	r := std.Registry()
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test.signed_lock_guard", Version: "1.0.0", Inputs: al.Ports{"object": al.Object, "field": al.String}, Output: al.Int, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("verification dispatched an atom")
		return nil, nil
	}}); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("../../examples/pinned-map/lookup.pack.json")
	if e != nil {
		t.Fatal(e)
	}
	raw = bytes.ReplaceAll(raw, []byte("object.get_int64@1.0.0"), []byte("test.signed_lock_guard@1.0.0"))
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	pack := write("guard.pack", raw)
	v, e := hubLockCommand(t.Context(), r.Snapshot(), []string{"hub-lock", "local.lookup.read@1.0.0", "--pack", pack, appShadowSHA(raw)})
	if e != nil {
		t.Fatal(e)
	}
	lock, ok := v.(renderedText)
	if !ok {
		t.Fatal("expected canonical lock bytes")
	}
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	defer clear(priv)
	sig := ed25519.Sign(priv, append([]byte("atomloom/hub-lock/v1\x00"), lock...))
	args := []string{"verify-signed-hub-lock", write("lock.json", lock), "--signature", write("signature.raw", sig), "--trusted-key", write("key.raw", pub), "--expect-key", appShadowSHA(pub), "--pack", pack}
	if v, e = hubSignedLockCommand(t.Context(), r.Snapshot(), args); v == nil || e != nil {
		t.Fatal("valid synthetic guard lock refused", e)
	}
}
