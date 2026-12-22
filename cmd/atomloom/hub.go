package main

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const maxHubPacks = 32

func hubCommand(ctx context.Context, base al.Snapshot, args []string) (any, error) {
	if args[0] == "hub-export" {
		if len(args) < 2 {
			return nil, al.Reject(al.Invalid)
		}
		return hubResolvedCommand(ctx, base, args[1], args[2:], true)
	}
	if len(args) > 2 && args[0] == "hub-run" && hubResolvesOrder(args[2:]) {
		return hubResolvedCommand(ctx, base, args[1], args[2:], false)
	}
	lib := packs.New(base)
	isRun := args[0] == "hub-run"
	typed := args[0] == "hub-search-typed"
	interfaceQuery := packs.InterfaceQuery{Inputs: al.Ports{}, Outputs: al.Ports{}}
	var key string
	var query packs.Query
	input := []byte("{}")
	i := 1
	if isRun {
		if len(args) < 2 || !al.ValidOperationKey(args[1]) {
			return nil, al.Reject(al.Invalid)
		}
		key = args[1]
		i++
	}
	seen := map[string]bool{}
	packCount := 0
	for i < len(args) {
		flag := args[i]
		if i+1 >= len(args) || args[i+1] == "" || (flag != "--pack" && !(typed && (flag == "--input-port" || flag == "--output-port")) && seen[flag]) {
			return nil, al.Reject(al.Invalid)
		}
		seen[flag] = true
		value := args[i+1]
		i += 2
		switch {
		case flag == "--pack":
			if i >= len(args) {
				return nil, al.Reject(al.Invalid)
			}
			packCount++
			if packCount > maxHubPacks {
				return nil, al.Reject(al.Limit)
			}
			b, err := readHubFile(value, 1<<20)
			if err != nil {
				return nil, err
			}
			if err := lib.InstallPinned(b, args[i]); err != nil {
				return nil, err
			}
			i++
		case isRun && flag == "--input":
			b, err := readHubFile(value, al.MaxBytes)
			if err != nil {
				return nil, err
			}
			input = b
		case typed && (flag == "--input-port" || flag == "--output-port"):
			name, kind, ok := strings.Cut(value, ":")
			fields := interfaceQuery.Inputs
			if flag == "--output-port" {
				fields = interfaceQuery.Outputs
			}
			if !ok || name == "" || kind == "" || fields[name] != "" || len(fields) == 16 {
				return nil, al.Reject(al.Invalid)
			}
			fields[name] = al.Kind(kind)
		case typed && flag == "--after":
			interfaceQuery.After = value
		case typed && flag == "--limit":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 128 || strconv.Itoa(n) != value {
				return nil, al.Reject(al.Invalid)
			}
			interfaceQuery.Limit = n
		case !isRun && flag == "--query":
			query.Text = value
		case !isRun && flag == "--id" && al.ValidOperationKey(value):
			query.Pack = value
		case !isRun && flag == "--version" && al.ValidOperationKey("hub@"+value):
			query.Version = value
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if !seen["--pack"] {
		return nil, al.Reject(al.Invalid)
	}
	if typed {
		interfaceQuery.Query = query
		return lib.SearchInterface(interfaceQuery)
	}
	if !isRun {
		return lib.Search(query), nil
	}
	plan, ok := lib.Lookup(key)
	if !ok {
		return nil, al.Reject(al.Version)
	}
	v, err := al.Decode(input)
	if err != nil {
		return nil, err
	}
	params, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return plan.Run(ctx, params)
}

// readHubFile deliberately accepts regular local files, not pipes or symlinks.
func readHubFile(path string, limit int64) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return nil, al.Reject(al.Unavailable)
	}
	f, err := openHubFile(path)
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, al.Reject(al.Unavailable)
	}
	if after.Size() > limit {
		return nil, al.Reject(al.Limit)
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if int64(len(raw)) > limit {
		return nil, al.Reject(al.Limit)
	}
	return raw, nil
}
