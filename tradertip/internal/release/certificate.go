// Package release verifies an independently signed, artifact-specific sandbox
// admission. A signature attests a review; it does not establish profitability,
// replace that review, authorize LIVE, or bypass order/risk checks.
package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const Version = 1
const SandboxAI2 = "AI2_SANDBOX"

// Binding covers exact immutable artifacts, not mutable display labels or P/L
// assertions. The runtime must obtain Code/Profile identities independently of
// the producer; integration with a complete engine profile remains mandatory.
type Binding struct {
	Scope            string `json:"scope"`
	CodeSHA256       string `json:"codeSHA256"`
	ProfileSHA256    string `json:"profileSHA256"`
	ArtifactSHA256   string `json:"artifactSHA256"`
	ModelSHA256      string `json:"modelSHA256"`
	DataSHA256       string `json:"dataSHA256"`
	StrategySHA256   string `json:"strategySHA256"`
	EvaluationSHA256 string `json:"evaluationSHA256"`
}

func Hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func (b Binding) Validate() error {
	if b.Scope != SandboxAI2 {
		return fmt.Errorf("release scope is not an AI2 sandbox admission; LIVE is unsupported")
	}
	for _, s := range []string{b.CodeSHA256, b.ProfileSHA256, b.ArtifactSHA256, b.ModelSHA256, b.DataSHA256, b.StrategySHA256, b.EvaluationSHA256} {
		decoded, err := hex.DecodeString(s)
		if err != nil || len(decoded) != sha256.Size || strings.ToLower(s) != s {
			return fmt.Errorf("release binding requires complete canonical SHA256 identities")
		}
	}
	return nil
}

type Review struct {
	Version      int       `json:"version"`
	Binding      Binding   `json:"binding"`
	Status       string    `json:"status"`
	ResearchID   string    `json:"researchID"`
	ValidationID string    `json:"validationID"`
	IssuedAt     time.Time `json:"issuedAt"`
	NotBefore    time.Time `json:"notBefore"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

func (r Review) validate() error {
	if err := r.Binding.Validate(); err != nil {
		return err
	}
	if r.Version != Version || r.Status != "VALIDATED_OOS" || strings.TrimSpace(r.ResearchID) == "" ||
		strings.TrimSpace(r.ValidationID) == "" || r.ResearchID == r.ValidationID || len(r.ResearchID) > 256 || len(r.ValidationID) > 256 ||
		r.IssuedAt.IsZero() || r.NotBefore.IsZero() || r.ExpiresAt.IsZero() || r.NotBefore.Before(r.IssuedAt) || !r.ExpiresAt.After(r.NotBefore) {
		return fmt.Errorf("independent OOS review identity, stage and bounded validity are required")
	}
	return nil
}

type Certificate struct {
	Review    Review `json:"review"`
	Signature string `json:"signature"`
}

// Sign accepts an issuer's in-memory key. Runtime consumers never receive this
// key. There is deliberately no key discovery or self-generated runtime trust.
func Sign(r Review, key ed25519.PrivateKey) (Certificate, error) {
	if len(key) != ed25519.PrivateKeySize {
		return Certificate{}, fmt.Errorf("invalid issuer private key")
	}
	r.IssuedAt, r.NotBefore, r.ExpiresAt = r.IssuedAt.UTC().Round(0), r.NotBefore.UTC().Round(0), r.ExpiresAt.UTC().Round(0)
	if err := r.validate(); err != nil {
		return Certificate{}, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return Certificate{}, err
	}
	return Certificate{Review: r, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))}, nil
}

// Grant has no exported fields or public unchecked constructor. Copying it or
// returning its Binding cannot change the verified review or extend its expiry.
type Grant struct {
	review Review
	id     string
}

func (g Grant) ID() string       { return g.id }
func (g Grant) Binding() Binding { return g.review.Binding }
func (g Grant) ValidFor(b Binding, now time.Time) bool {
	return g.id != "" && b == g.review.Binding && !now.IsZero() && !now.Before(g.review.NotBefore) && now.Before(g.review.ExpiresAt)
}

func Verify(c Certificate, trust ed25519.PublicKey, expected Binding, now time.Time) (Grant, error) {
	if len(trust) != ed25519.PublicKeySize || expected.Validate() != nil || c.Review.validate() != nil || c.Review.Binding != expected {
		return Grant{}, fmt.Errorf("release issuer, scope, review or runtime binding mismatch")
	}
	if now.IsZero() || now.Before(c.Review.NotBefore) || !now.Before(c.Review.ExpiresAt) {
		return Grant{}, fmt.Errorf("release is not currently valid")
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(c.Signature)
	raw, marshalErr := json.Marshal(c.Review)
	if err != nil || marshalErr != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(trust, raw, sig) {
		return Grant{}, fmt.Errorf("independent release signature verification failed")
	}
	return Grant{review: c.Review, id: Hash(append(raw, sig...))}, nil
}

// CheckJSON rejects Go-equivalent keys, trailing data and excessive depth before
// typed parsing. Unicode and case aliases cannot change an independently read review.
func CheckJSON(raw []byte) error {
	if len(raw) == 0 || len(raw) > 16<<20 {
		return fmt.Errorf("JSON artifact exceeds size budget or is empty")
	}
	return strictjson.Check(raw)
}

func Decode(raw []byte) (Certificate, error) {
	var c Certificate
	if len(raw) > 1<<20 {
		return c, fmt.Errorf("release certificate exceeds size budget")
	}
	if err := CheckJSON(raw); err != nil {
		return c, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	err := d.Decode(&c)
	return c, err
}
