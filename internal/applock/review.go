package applock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

func checksum(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ReviewStock checks two explicitly supplied byte artifacts, without resolving
// packs, serving routes, or dispatching any formula handlers.
func ReviewStock(ctx context.Context, atoms al.Snapshot, manifest, lock []byte, expectedLock string) (*apphost.Application, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !ValidPin(expectedLock) {
		return nil, al.Reject(al.Invalid)
	}
	if len(lock) > MaxBytes || len(manifest) > MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if checksum(lock) != expectedLock {
		return nil, al.Reject(al.Conflict)
	}
	expected, err := Decode(lock)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if len(expected.PackSHA256) != 0 {
		return nil, al.Reject(al.Denied)
	}
	if checksum(manifest) != expected.ManifestSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	app, err := apphost.Compile(manifest, atoms)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	exact, err := FromReport(manifest, nil, app.Report())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if Compare(expected, exact).Status != "unchanged" {
		return nil, al.Reject(al.Conflict)
	}
	return app, nil
}
