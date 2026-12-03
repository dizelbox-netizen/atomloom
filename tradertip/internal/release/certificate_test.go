package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func releaseFixture(t *testing.T) (Review, ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	h := func(s string) string { return Hash([]byte("synthetic-certificate-test:" + s)) }
	b := Binding{Scope: SandboxAI2, CodeSHA256: h("code"), ProfileSHA256: h("profile"), ArtifactSHA256: h("artifact"), ModelSHA256: h("model"), DataSHA256: h("data"), StrategySHA256: h("strategy"), EvaluationSHA256: h("evaluation")}
	return Review{Version: Version, Binding: b, Status: "VALIDATED_OOS", ResearchID: "synthetic-research", ValidationID: "synthetic-validator", IssuedAt: now, NotBefore: now, ExpiresAt: now.Add(time.Hour)}, public, private
}

func TestIndependentReleaseValidSignatureAndImmutableGrant(t *testing.T) {
	r, pub, key := releaseFixture(t)
	c, err := Sign(r, key)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Verify(c, pub, r.Binding, r.IssuedAt)
	if err != nil || !g.ValidFor(r.Binding, r.IssuedAt) || g.ID() == "" {
		t.Fatal("valid independent signature rejected", err)
	}
	copy := g.Binding()
	copy.ProfileSHA256 = Hash([]byte("modified"))
	if g.ValidFor(copy, r.IssuedAt) || (Grant{}).ValidFor(r.Binding, r.IssuedAt) {
		t.Fatal("unchecked or mutated grant acquired authority")
	}
}

func TestIndependentReleaseRejectsEveryBindingMutation(t *testing.T) {
	r, pub, key := releaseFixture(t)
	c, _ := Sign(r, key)
	for _, change := range []func(*Binding){
		func(b *Binding) { b.CodeSHA256 = Hash([]byte("other-code")) },
		func(b *Binding) { b.ProfileSHA256 = Hash([]byte("other-profile")) },
		func(b *Binding) { b.ArtifactSHA256 = Hash([]byte("other-artifact")) },
		func(b *Binding) { b.ModelSHA256 = Hash([]byte("other-model")) },
		func(b *Binding) { b.DataSHA256 = Hash([]byte("other-data")) },
		func(b *Binding) { b.StrategySHA256 = Hash([]byte("other-strategy")) },
		func(b *Binding) { b.EvaluationSHA256 = Hash([]byte("other-evaluation")) },
		func(b *Binding) { b.Scope = "LIVE" },
	} {
		expected := r.Binding
		change(&expected)
		if _, err := Verify(c, pub, expected, r.IssuedAt); err == nil {
			t.Fatal("changed runtime binding accepted")
		}
		forged := c
		forged.Review.Binding = expected
		if _, err := Verify(forged, pub, expected, r.IssuedAt); err == nil {
			t.Fatal("edited certificate accepted without issuer signature")
		}
	}
}

func TestIndependentReleaseRequiresTrustedIssuerAndSignature(t *testing.T) {
	r, pub, key := releaseFixture(t)
	c, _ := Sign(r, key)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	forged, _ := Sign(r, other)
	for _, bad := range []Certificate{forged, {Review: r}, {Review: r, Signature: "approved"}} {
		if _, err := Verify(bad, pub, r.Binding, r.IssuedAt); err == nil {
			t.Fatal("producer's assertion or unknown issuer authorized release")
		}
	}
	if _, err := Verify(c, nil, r.Binding, r.IssuedAt); err == nil {
		t.Fatal("missing independently pinned trust accepted")
	}
}

func TestIndependentReleaseExpiryIsNotRenewedByReading(t *testing.T) {
	r, pub, key := releaseFixture(t)
	c, _ := Sign(r, key)
	g, _ := Verify(c, pub, r.Binding, r.IssuedAt)
	for _, at := range []time.Time{{}, r.NotBefore.Add(-time.Nanosecond), r.ExpiresAt, r.ExpiresAt.Add(time.Hour)} {
		if _, err := Verify(c, pub, r.Binding, at); err == nil || g.ValidFor(r.Binding, at) {
			t.Fatal("future/expired review acquired authority", at)
		}
	}
}

func TestIndependentReleaseRejectsUnvalidatedOrSelfReviewedCandidate(t *testing.T) {
	r, _, key := releaseFixture(t)
	for _, change := range []func(*Review){
		func(r *Review) { r.Status = "TESTED" },
		func(r *Review) { r.Status = "IMPLEMENTED" },
		func(r *Review) { r.ValidationID = r.ResearchID },
		func(r *Review) { r.ValidationID = "" },
		func(r *Review) { r.Version++ },
		func(r *Review) { r.ExpiresAt = r.NotBefore },
		func(r *Review) { r.Binding.Scope = "LIVE_APPROVED" },
		func(r *Review) { r.Binding.ProfileSHA256 = "" },
	} {
		bad := r
		change(&bad)
		if _, err := Sign(bad, key); err == nil {
			t.Fatal("incomplete or unvalidated release signed")
		}
	}
}

func TestIndependentReleaseStrictJSON(t *testing.T) {
	r, _, key := releaseFixture(t)
	c, _ := Sign(r, key)
	raw, _ := json.Marshal(c)
	if _, err := Decode(raw); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`{"review":{},"review":{},"signature":""}`, `{"review":{"binding":{"scope":"AI2_SANDBOX","scope":"LIVE"}}}`, `{} {}`, `{"unknown":true}`, strings.Repeat("[", 66) + "0" + strings.Repeat("]", 66)} {
		if _, err := Decode([]byte(text)); err == nil {
			t.Fatal("ambiguous/unrecorded certificate accepted", text)
		}
	}
	for _, text := range []string{`{"a":1,"a":2}`, `{"nested":[{"x":1,"x":2}]}`, `[] true`} {
		if err := CheckJSON([]byte(text)); err == nil {
			t.Fatal("ambiguous artifact accepted")
		}
	}
}
