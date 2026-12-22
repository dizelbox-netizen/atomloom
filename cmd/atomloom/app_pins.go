package main

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const appPinnedFileBytes = 1 << 20
const appPinnedTotalBytes = 8 << 20

type appCLIOptions struct {
	address  string
	announce bool
	lockPath string
	legacy   []string
	pinned   []formulaPack
}

// Parse all flags before opening any manifest; mixing trust modes must never
// cause a fallback to an unpinned reader or a partial dependency load.
func parseAppCLIOptions(command string, args []string) (appCLIOptions, error) {
	opts := appCLIOptions{address: "127.0.0.1:7070"}
	addrSet := false
	for len(args) > 0 {
		switch args[0] {
		case "--announce-address":
			if command != "serve" || opts.announce {
				return appCLIOptions{}, al.Reject(al.Invalid)
			}
			opts.announce = true
			args = args[1:]
		case "--addr":
			if command != "serve" || addrSet || len(args) < 2 {
				return appCLIOptions{}, al.Reject(al.Invalid)
			}
			opts.address, addrSet = args[1], true
			args = args[2:]
		case "--lock":
			if (command != "serve" && command != "app-contract") || len(args) < 2 || opts.lockPath != "" || len(opts.legacy) != 0 || !formulaOptionPath(args[1]) || strings.IndexByte(args[1], 0) >= 0 {
				return appCLIOptions{}, al.Reject(al.Invalid)
			}
			opts.lockPath = args[1]
			args = args[2:]
		case "--pack":
			if len(args) < 2 || len(opts.pinned) != 0 || opts.lockPath != "" {
				return appCLIOptions{}, al.Reject(al.Invalid)
			}
			// Trusted legacy behavior is deliberately unchanged.
			opts.legacy = append(opts.legacy, args[1])
			args = args[2:]
		case "--pinned-pack":
			if len(args) < 3 || len(opts.legacy) != 0 || !formulaOptionPath(args[1]) || strings.IndexByte(args[1], 0) >= 0 || !formulaPin(args[2]) {
				return appCLIOptions{}, al.Reject(al.Invalid)
			}
			if len(opts.pinned) >= maxHubPacks {
				return appCLIOptions{}, al.Reject(al.Limit)
			}
			opts.pinned = append(opts.pinned, formulaPack{path: args[1], pin: args[2]})
			args = args[3:]
		default:
			return appCLIOptions{}, al.Reject(al.Invalid)
		}
	}
	if opts.announce && opts.lockPath == "" {
		return appCLIOptions{}, al.Reject(al.Invalid)
	}
	return opts, nil
}

func appCLICompiler(ctx context.Context, s al.Snapshot, opts appCLIOptions) (al.Compiler, error) {
	lib := packs.New(s)
	for _, path := range opts.legacy {
		if ctx.Err() != nil {
			return al.Compiler{}, al.Reject(al.Canceled)
		}
		raw, e := read(path)
		if e != nil {
			return al.Compiler{}, e
		}
		if e = lib.Install(raw); e != nil {
			return al.Compiler{}, e
		}
	}
	remaining := int64(appPinnedTotalBytes)
	for _, pack := range opts.pinned {
		if ctx.Err() != nil {
			return al.Compiler{}, al.Reject(al.Canceled)
		}
		raw, e := readHubFile(pack.path, min(remaining, int64(appPinnedFileBytes)))
		if e != nil {
			return al.Compiler{}, e
		}
		remaining -= int64(len(raw))
		if e = lib.InstallPinned(raw, pack.pin); e != nil {
			return al.Compiler{}, e
		}
	}
	if ctx.Err() != nil {
		return al.Compiler{}, al.Reject(al.Canceled)
	}
	return lib.Compiler(), nil
}

func loadAppCLI(ctx context.Context, s al.Snapshot, manifest string, opts appCLIOptions) (*apphost.Application, error) {
	compiler, err := appCLICompiler(ctx, s, opts)
	if err != nil {
		return nil, err
	}
	var raw []byte
	var e error
	if len(opts.pinned) > 0 {
		raw, e = readHubFile(manifest, appPinnedFileBytes)
	} else {
		raw, e = read(manifest)
	}
	if e != nil {
		return nil, e
	}
	return compileAppCLIBytes(ctx, raw, compiler)
}

func compileAppCLIBytes(ctx context.Context, raw []byte, compiler al.Compiler) (*apphost.Application, error) {
	app, e := apphost.CompileWith(raw, compiler)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return app, nil
}

// loadAppCLIFromBytes binds compilation to the exact owner-supplied source
// bytes already read by an offline provenance caller.
func loadAppCLIFromBytes(ctx context.Context, s al.Snapshot, raw []byte, opts appCLIOptions) (*apphost.Application, error) {
	compiler, e := appCLICompiler(ctx, s, opts)
	if e != nil {
		return nil, e
	}
	return compileAppCLIBytes(ctx, raw, compiler)
}

// compileAppCommand performs the same local compilation for check-app,
// serve, and trusted callers that need an app without opening a listener.
func compileAppCommand(ctx context.Context, s al.Snapshot, args []string) (*apphost.Application, string, error) {
	if len(args) < 2 || (args[0] != "check-app" && args[0] != "serve" && args[0] != "app-contract") {
		return nil, "", al.Reject(al.Invalid)
	}
	opts, e := parseAppCLIOptions(args[0], args[2:])
	if e != nil {
		return nil, "", e
	}
	if opts.announce {
		// Announcing requires the dedicated execution path with a writer.
		return nil, "", al.Reject(al.Invalid)
	}
	app, e := compileAppOptions(ctx, s, args[1], opts)
	if e != nil {
		return nil, "", e
	}
	return app, opts.address, nil
}

func compileAppOptions(ctx context.Context, s al.Snapshot, manifest string, opts appCLIOptions) (*apphost.Application, error) {
	if opts.lockPath != "" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		expected, e := readAppLock(opts.lockPath)
		if e != nil {
			return nil, e
		}
		app, actual, e := rebuildAppLock(ctx, s, manifest, opts)
		if e != nil {
			return nil, e
		}
		if diffAppLocks(expected, actual).Status != "unchanged" {
			return nil, al.Reject(al.Conflict)
		}
		return app, nil
	}
	app, e := loadAppCLI(ctx, s, manifest, opts)
	if e != nil {
		return nil, e
	}
	return app, nil
}

func appCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	return appCommandWithListener(ctx, s, args, apphost.Listen)
}

func appCommandWithListener(ctx context.Context, s al.Snapshot, args []string, listen func(context.Context, string, *apphost.Application) error) (any, error) {
	app, address, e := compileAppCommand(ctx, s, args)
	if e != nil {
		return nil, e
	}
	if args[0] == "serve" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if e = listen(ctx, address, app); e != nil {
			return nil, e
		}
	}
	if args[0] == "app-contract" {
		return app.Contract(), nil
	}
	return app.Report(), nil
}
