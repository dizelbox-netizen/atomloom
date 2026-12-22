package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/internal/applock"
)

const appLockMaxBytes = applock.MaxBytes

type appLock = applock.Lock
type appLockRoute = applock.Route
type appLockComparison = applock.Comparison

func appLockPath(s string) bool                 { return applock.ValidPath(s) }
func appLockPort(s string) bool                 { return applock.ValidPort(s) }
func decodeAppLock(raw []byte) (appLock, error) { return applock.Decode(raw) }
func diffAppLocks(expected, actual appLock) appLockComparison {
	return applock.Compare(expected, actual)
}

func appLockFromReport(raw []byte, opts appCLIOptions, report apphost.Report) (appLock, error) {
	pins := make([]string, len(opts.pinned))
	for i, p := range opts.pinned {
		pins[i] = p.pin
	}
	return applock.FromReport(raw, pins, report)
}

func readAppLock(path string) (appLock, error) {
	return readPinnedAppLock(path, "")
}

func appLockBytesMatch(raw []byte, expected string) bool {
	if expected == "" {
		return true
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]) == expected
}

func readPinnedAppLock(path, expected string) (appLock, error) {
	raw, e := readHubFile(path, appLockMaxBytes)
	if e != nil {
		return appLock{}, al.Reject(al.CodeOf(e))
	}
	if !appLockBytesMatch(raw, expected) {
		return appLock{}, al.Reject(al.Conflict)
	}
	return decodeAppLock(raw)
}

// rebuildAppLock returns the exact application that the metadata describes.
// Its owner-supplied manifest is read once; no handler or listener is run.
func rebuildAppLock(ctx context.Context, s al.Snapshot, manifest string, opts appCLIOptions) (*apphost.Application, appLock, error) {
	return rebuildPinnedAppLock(ctx, s, manifest, "", opts)
}

func rebuildPinnedAppLock(ctx context.Context, s al.Snapshot, manifest, expected string, opts appCLIOptions) (*apphost.Application, appLock, error) {
	if len(opts.legacy) > 0 || !formulaOptionPath(manifest) || strings.IndexByte(manifest, 0) >= 0 {
		return nil, appLock{}, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, appLock{}, al.Reject(al.Canceled)
	}
	raw, e := readHubFile(manifest, appPinnedFileBytes)
	if e != nil {
		return nil, appLock{}, al.Reject(al.CodeOf(e))
	}
	if !appLockBytesMatch(raw, expected) {
		return nil, appLock{}, al.Reject(al.Conflict)
	}
	app, e := loadAppCLIFromBytes(ctx, s, raw, opts)
	if e != nil {
		return nil, appLock{}, al.Reject(al.CodeOf(e))
	}
	current, e := appLockFromReport(raw, opts, app.Report())
	if e != nil {
		return nil, appLock{}, e
	}
	return app, current, nil
}

func appLockCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) < 2 || (args[0] != "app-lock" && args[0] != "verify-app-lock") ||
		!formulaOptionPath(args[1]) || strings.IndexByte(args[1], 0) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	flags := args[2:]
	var previous string
	if args[0] == "verify-app-lock" {
		if len(flags) < 2 || flags[0] != "--lock" || !formulaOptionPath(flags[1]) || strings.IndexByte(flags[1], 0) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		previous = flags[1]
		flags = flags[2:]
	}
	var expectedManifest, expectedLock string
	if len(flags) > 0 && flags[0] == "--expect-manifest" {
		if len(flags) < 2 || !formulaPin(flags[1]) || args[1] == "-" {
			return nil, al.Reject(al.Invalid)
		}
		expectedManifest, flags = flags[1], flags[2:]
		if previous != "" {
			if len(flags) < 2 || flags[0] != "--expect-lock" || !formulaPin(flags[1]) || previous == "-" {
				return nil, al.Reject(al.Invalid)
			}
			expectedLock, flags = flags[1], flags[2:]
		}
	}
	opts, e := parseAppCLIOptions("check-app", flags)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(opts.legacy) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	var old appLock
	if previous != "" {
		old, e = readPinnedAppLock(previous, expectedLock)
		if e != nil {
			return nil, e
		}
	}
	_, current, e := rebuildPinnedAppLock(ctx, s, args[1], expectedManifest, opts)
	if e != nil {
		return nil, e
	}
	if previous != "" {
		return diffAppLocks(old, current), nil
	}
	return current, nil
}
